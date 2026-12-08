use axum::{
    extract::{Query, State},
    http::StatusCode,
    response::IntoResponse,
    routing::get,
    Json, Router,
};
use r2d2::{CustomizeConnection, Pool};
use r2d2_sqlite::SqliteConnectionManager;
use rusqlite::{params, Connection};
use serde::{Deserialize, Serialize};
use std::{
    env,
    net::SocketAddr,
    sync::{
        atomic::{AtomicU64, Ordering},
        Arc,
    },
    time::{SystemTime, UNIX_EPOCH},
};

#[derive(Debug)]
struct SqlitePragmaCustomizer;

impl CustomizeConnection<Connection, rusqlite::Error> for SqlitePragmaCustomizer {
    fn on_acquire(&self, conn: &mut Connection) -> Result<(), rusqlite::Error> {
        conn.execute_batch(
            "PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA busy_timeout=5000;",
        )
    }
}

#[derive(Clone)]
struct AppState {
    pool: Pool<SqliteConnectionManager>,
    counter: Arc<AtomicU64>,
}

#[derive(Serialize)]
struct PingResponse {
    ok: bool,
    framework: &'static str,
}

#[derive(Serialize)]
struct Item {
    id: i64,
    code: String,
    name: String,
    status: String,
    price: i64,
    created_at: String,
}

#[derive(Deserialize)]
struct ListQuery {
    page: Option<i64>,
    #[serde(rename = "pageSize")]
    page_size: Option<i64>,
    status: Option<String>,
}

#[derive(Serialize)]
struct ListResponse {
    data: Vec<Item>,
    total: i64,
    page: i64,
    #[serde(rename = "pageSize")]
    page_size: i64,
}

#[derive(Deserialize)]
struct CreateItemRequest {
    name: String,
    price: i64,
    status: String,
}

#[derive(Serialize)]
struct ErrorResponse {
    error: String,
}

async fn ping() -> Json<PingResponse> {
    Json(PingResponse {
        ok: true,
        framework: "axum",
    })
}

async fn list_items(
    State(state): State<AppState>,
    Query(q): Query<ListQuery>,
) -> impl IntoResponse {
    let page = q.page.unwrap_or(1).max(1);
    let page_size = q.page_size.unwrap_or(20).clamp(1, 100);
    let status = q.status.unwrap_or_default().trim().to_string();
    let offset = (page - 1) * page_size;
    let pool = state.pool.clone();

    let res = tokio::task::spawn_blocking(move || -> Result<(Vec<Item>, i64), String> {
        let conn = pool.get().map_err(|e| e.to_string())?;
        let (total, items) = if !status.is_empty() {
            let total: i64 = conn
                .query_row(
                    "SELECT COUNT(*) FROM items WHERE status = ?1",
                    params![&status],
                    |row| row.get(0),
                )
                .map_err(|e| e.to_string())?;
            let mut stmt = conn
                .prepare_cached(
                    "SELECT id, code, name, status, price, created_at FROM items WHERE status = ?1 ORDER BY id DESC LIMIT ?2 OFFSET ?3",
                )
                .map_err(|e| e.to_string())?;
            let rows = stmt
                .query_map(params![&status, page_size, offset], |row| {
                    Ok(Item {
                        id: row.get(0)?,
                        code: row.get(1)?,
                        name: row.get(2)?,
                        status: row.get(3)?,
                        price: row.get(4)?,
                        created_at: row.get(5)?,
                    })
                })
                .map_err(|e| e.to_string())?;
            let mut items = Vec::with_capacity(page_size as usize);
            for r in rows {
                items.push(r.map_err(|e| e.to_string())?);
            }
            (total, items)
        } else {
            let total: i64 = conn
                .query_row("SELECT COUNT(*) FROM items", [], |row| row.get(0))
                .map_err(|e| e.to_string())?;
            let mut stmt = conn
                .prepare_cached(
                    "SELECT id, code, name, status, price, created_at FROM items ORDER BY id DESC LIMIT ?1 OFFSET ?2",
                )
                .map_err(|e| e.to_string())?;
            let rows = stmt
                .query_map(params![page_size, offset], |row| {
                    Ok(Item {
                        id: row.get(0)?,
                        code: row.get(1)?,
                        name: row.get(2)?,
                        status: row.get(3)?,
                        price: row.get(4)?,
                        created_at: row.get(5)?,
                    })
                })
                .map_err(|e| e.to_string())?;
            let mut items = Vec::with_capacity(page_size as usize);
            for r in rows {
                items.push(r.map_err(|e| e.to_string())?);
            }
            (total, items)
        };
        Ok((items, total))
    })
    .await;

    match res {
        Ok(Ok((data, total))) => (
            StatusCode::OK,
            Json(ListResponse {
                data,
                total,
                page,
                page_size,
            }),
        )
            .into_response(),
        Ok(Err(err)) => (
            StatusCode::INTERNAL_SERVER_ERROR,
            Json(ErrorResponse { error: err }),
        )
            .into_response(),
        Err(err) => (
            StatusCode::INTERNAL_SERVER_ERROR,
            Json(ErrorResponse {
                error: err.to_string(),
            }),
        )
            .into_response(),
    }
}

async fn create_item(
    State(state): State<AppState>,
    Json(payload): Json<CreateItemRequest>,
) -> impl IntoResponse {
    let name = payload.name.trim().to_string();
    if name.is_empty() || name.chars().count() > 100 {
        return (
            StatusCode::BAD_REQUEST,
            Json(ErrorResponse {
                error: "name must be non-empty and <= 100 chars".into(),
            }),
        )
            .into_response();
    }
    if payload.price < 0 {
        return (
            StatusCode::BAD_REQUEST,
            Json(ErrorResponse {
                error: "price must be >= 0".into(),
            }),
        )
            .into_response();
    }
    if payload.status != "active" && payload.status != "archived" {
        return (
            StatusCode::BAD_REQUEST,
            Json(ErrorResponse {
                error: "status must be 'active' or 'archived'".into(),
            }),
        )
            .into_response();
    }

    let seq = state.counter.fetch_add(1, Ordering::Relaxed);
    let ts = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_nanos();
    let code = format!("AXM-{}-{}", ts, seq);
    let status = payload.status;
    let price = payload.price;
    let pool = state.pool.clone();

    let res = tokio::task::spawn_blocking(move || -> Result<Item, String> {
        let conn = pool.get().map_err(|e| e.to_string())?;
        let item = conn
            .query_row(
                "INSERT INTO items (code, name, status, price, created_at) VALUES (?1, ?2, ?3, ?4, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')) RETURNING id, code, name, status, price, created_at",
                params![&code, &name, &status, price],
                |row| {
                    Ok(Item {
                        id: row.get(0)?,
                        code: row.get(1)?,
                        name: row.get(2)?,
                        status: row.get(3)?,
                        price: row.get(4)?,
                        created_at: row.get(5)?,
                    })
                },
            )
            .map_err(|e| e.to_string())?;
        Ok(item)
    })
    .await;

    match res {
        Ok(Ok(item)) => (StatusCode::CREATED, Json(item)).into_response(),
        Ok(Err(err)) => (
            StatusCode::INTERNAL_SERVER_ERROR,
            Json(ErrorResponse { error: err }),
        )
            .into_response(),
        Err(err) => (
            StatusCode::INTERNAL_SERVER_ERROR,
            Json(ErrorResponse {
                error: err.to_string(),
            }),
        )
            .into_response(),
    }
}

#[tokio::main]
async fn main() {
    let port: u16 = env::var("BENCH_PORT")
        .ok()
        .and_then(|v| v.parse().ok())
        .unwrap_or(18080);
    let db_path = env::var("BENCH_DB").expect("BENCH_DB environment variable must be set");

    let manager = SqliteConnectionManager::file(&db_path);
    let pool = Pool::builder()
        .max_size(16)
        .connection_customizer(Box::new(SqlitePragmaCustomizer))
        .build(manager)
        .expect("failed to build SQLite pool");

    // Verify initial connection
    {
        let _conn = pool.get().expect("failed to connect to BENCH_DB");
    }

    let state = AppState {
        pool,
        counter: Arc::new(AtomicU64::new(1)),
    };

    let app = Router::new()
        .route("/api/ping", get(ping))
        .route("/api/items", get(list_items).post(create_item))
        .with_state(state);

    let addr = SocketAddr::from(([127, 0, 0, 1], port));
    let listener = tokio::net::TcpListener::bind(addr)
        .await
        .expect("failed to bind address");
    axum::serve(listener, app).await.expect("server error");
}
