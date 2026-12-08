<?php

namespace app\controller;

use PDO;
use support\Request;
use support\Response;

class BenchController
{
    private static ?PDO $pdo = null;

    private static function db(): PDO
    {
        if (self::$pdo !== null) {
            return self::$pdo;
        }

        $dbPath = getenv('BENCH_DB');
        if ($dbPath === false || $dbPath === '') {
            throw new \RuntimeException('BENCH_DB environment variable is not set');
        }

        $pdo = new PDO('sqlite:' . $dbPath, null, null, [
            PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION,
            PDO::ATTR_DEFAULT_FETCH_MODE => PDO::FETCH_ASSOC,
        ]);
        $pdo->exec('PRAGMA journal_mode=WAL;');
        $pdo->exec('PRAGMA synchronous=NORMAL;');
        $pdo->exec('PRAGMA busy_timeout=5000;');

        self::$pdo = $pdo;
        return self::$pdo;
    }

    public function ping(Request $request): Response
    {
        return new Response(
            200,
            ['Content-Type' => 'application/json'],
            '{"ok":true,"framework":"webman"}'
        );
    }

    public function listItems(Request $request): Response
    {
        $page = max(1, (int) $request->get('page', 1));
        $pageSize = max(1, min(100, (int) $request->get('pageSize', 20)));
        $status = trim((string) $request->get('status', ''));
        $offset = ($page - 1) * $pageSize;

        $pdo = self::db();

        if ($status !== '') {
            $countStmt = $pdo->prepare('SELECT COUNT(*) FROM items WHERE status = :status');
            $countStmt->bindValue(':status', $status, PDO::PARAM_STR);
            $countStmt->execute();
            $total = (int) $countStmt->fetchColumn();

            $stmt = $pdo->prepare(
                'SELECT id, code, name, status, price, created_at FROM items WHERE status = :status ORDER BY id DESC LIMIT :limit OFFSET :offset'
            );
            $stmt->bindValue(':status', $status, PDO::PARAM_STR);
        } else {
            $total = (int) $pdo->query('SELECT COUNT(*) FROM items')->fetchColumn();

            $stmt = $pdo->prepare(
                'SELECT id, code, name, status, price, created_at FROM items ORDER BY id DESC LIMIT :limit OFFSET :offset'
            );
        }

        $stmt->bindValue(':limit', $pageSize, PDO::PARAM_INT);
        $stmt->bindValue(':offset', $offset, PDO::PARAM_INT);
        $stmt->execute();

        $rows = [];
        while ($row = $stmt->fetch(PDO::FETCH_ASSOC)) {
            $rows[] = [
                'id' => (int) $row['id'],
                'code' => (string) $row['code'],
                'name' => (string) $row['name'],
                'status' => (string) $row['status'],
                'price' => (int) $row['price'],
                'created_at' => (string) $row['created_at'],
            ];
        }

        return new Response(
            200,
            ['Content-Type' => 'application/json'],
            json_encode([
                'data' => $rows,
                'total' => $total,
                'page' => $page,
                'pageSize' => $pageSize,
            ], JSON_UNESCAPED_UNICODE)
        );
    }

    public function createItem(Request $request): Response
    {
        $raw = $request->rawBody();
        $payload = json_decode($raw, true);
        if (!is_array($payload)) {
            return new Response(
                422,
                ['Content-Type' => 'application/json'],
                '{"error":"invalid JSON payload"}'
            );
        }

        $name = isset($payload['name']) && is_string($payload['name']) ? trim($payload['name']) : '';
        if ($name === '' || mb_strlen($name) > 100) {
            return new Response(
                422,
                ['Content-Type' => 'application/json'],
                '{"error":"name must be non-empty and <= 100 chars"}'
            );
        }

        if (!isset($payload['price']) || !is_int($payload['price']) && !(is_numeric($payload['price']) && (string) (int) $payload['price'] === (string) $payload['price'])) {
            return new Response(
                422,
                ['Content-Type' => 'application/json'],
                '{"error":"price must be an integer >= 0"}'
            );
        }
        $price = (int) $payload['price'];
        if ($price < 0) {
            return new Response(
                422,
                ['Content-Type' => 'application/json'],
                '{"error":"price must be >= 0"}'
            );
        }

        $status = isset($payload['status']) && is_string($payload['status']) ? $payload['status'] : '';
        if ($status !== 'active' && $status !== 'archived') {
            return new Response(
                422,
                ['Content-Type' => 'application/json'],
                '{"error":"status must be active or archived"}'
            );
        }

        $code = 'WBM-' . bin2hex(random_bytes(8));
        $createdAt = gmdate('Y-m-d\TH:i:s\Z');

        $pdo = self::db();
        $stmt = $pdo->prepare(
            'INSERT INTO items (code, name, status, price, created_at) VALUES (:code, :name, :status, :price, :created_at)'
        );
        $stmt->execute([
            ':code' => $code,
            ':name' => $name,
            ':status' => $status,
            ':price' => $price,
            ':created_at' => $createdAt,
        ]);
        $id = (int) $pdo->lastInsertId();

        return new Response(
            201,
            ['Content-Type' => 'application/json'],
            json_encode([
                'id' => $id,
                'code' => $code,
                'name' => $name,
                'status' => $status,
                'price' => $price,
                'created_at' => $createdAt,
            ], JSON_UNESCAPED_UNICODE)
        );
    }
}
