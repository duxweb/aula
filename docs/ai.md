# AI, knowledge and MCP

The starter includes `ai` and `knowledge`. Configure an enabled provider,
chat model and assistant before using the sidebar. Configure an embedding
model before creating a knowledge base.

Protocols come from `ai.model.drivers`. Built-ins are OpenAI compatible,
Anthropic and Gemini. Chat and embeddings use Eino's official components:
[OpenAI embeddings](https://github.com/cloudwego/eino-ext/tree/main/components/embedding/openai)
and [Gemini embeddings](https://github.com/cloudwego/eino-ext/tree/main/components/embedding/gemini).
An adapter orders indexed OpenAI-compatible embedding responses. Gemini
distinguishes document and retrieval-query tasks.

## Credentials and conversations

The AI module creates `config/ai.key` with owner-only permissions in a Setup
project. Persist and back it up with the database configuration. Alternatively
set `AULA_AI_ENCRYPTION_KEY` consistently on every instance. Provider credentials
are authenticated-encrypted, omitted from API records and preserved when an
edit leaves the credential blank.

History is stored as Eino messages. Browser-supplied history is not authoritative.
Requests accept a new user message, decisions for owned pending approvals, or
results matching persisted browser tool calls. Session changes are serialized
with the configured application lock.

`ask` requests approval for writes. `auto` permits ordinary writes; destructive
tools always require approval. Tools are permission-filtered and checked again
at execution. Audit records and token usage are persisted. Model switching
strips incompatible reasoning/UI extras from model input and is blocked while
a tool call is pending.

The SSE adapter handles text, reasoning, tools, approvals and UI metadata.
Stored/streamed extras support sources, files, questions, answers, plans, diffs
and Lumi Specs. Provider/persistence failures finish the stream with an error.

Register tools with `Kit.Tools()`, adapt contracts with `ToolFromRequest`, or use
the optional `runa/ai/tool/crudtool` package for selected CRUD actions. The CRUD
adapter runs the original route, including middleware and validation.

## Knowledge

Each base selects a vector driver and embedding model. The initial `database`
driver uses the application SQL connection. Creation probes dimensions and
creates a collection. Driver, configuration and embedding model are immutable
afterward; create another base to change them.

PostgreSQL requires pgvector and uses HNSW. Extension permission errors explain
the required `CREATE EXTENSION vector;` action. SQLite/MySQL use BLOB vectors
and cosine similarity in Go. Large collections should use PostgreSQL or a
source-module external adapter.

Uploads accept up to 20 MiB. Text/Markdown and Open XML Office formats need no
external programs. PDF requires Poppler's `pdftotext`; image OCR requires
Tesseract and language data. The starter Docker image includes these executables.
`Module.Parsers` or `rag.parsers` can replace/extend parsers.

Chunking respects Unicode boundaries, caps overlap, batches embeddings and
bounds document expansion. SQL upserts are transactional. Files use private
storage. Document deletion removes its vectors/file; base deletion removes
its collection/documents. Cleanup avoids long-lived CRUD transactions.

`knowledge.search` is also a permissioned read tool for assistants and MCP.

## MCP

Create a token in the AI menu. It is shown once, bound to the creating
administrator and stored only as a hash. The Streamable HTTP endpoint is
`/api/mcp/ai`.

Tokens expose authorized read tools by default. Explicit `allow_write` adds
ordinary writes, controlled by the MCP client's confirmation flow. Destructive
tools are never exposed. Permissions, revocation and expiry are checked on every
transport request; calls are audited as the token owner.

Local tests use an HTTP model stub and require no paid provider keys. Cloud
accounts and external queue/vector services need deployment configuration.
