# Core Indexer API

This is the API service for the Core Indexer project, built with Go Fiber.

## Prerequisites

- Go 1.21 or higher
- Git
- Air (for hot reloading)

## Setup

1. Install dependencies:

```bash
go mod download
```

2. Create a `.env` file in the root directory (optional):

```bash
PORT=8080
```

## Running the Application

### Development Mode (with Hot Reload)

To run the application with hot reload (recommended for development):

```bash
air
```

The server will automatically restart when you make changes to the code.

### Production Mode

To run the application without hot reload:

```bash
go run main.go
```

The server will start on port 3000 by default (or the port specified in your .env file).

## API Endpoints

- `GET /indexer/`: Welcome message
- `GET /indexer/health`: Health check endpoint
- `GET /indexer/swagger/*`: Swagger documentation

## Project Structure

```
api/
├── main.go           # Application entry point
├── routes/           # Route definitions
│   └── routes.go
├── dto/             # Data Transfer Objects
│   └── nft.go
├── go.mod           # Go module file
├── .air.toml        # Air configuration
└── README.md        # This file
```

## Pagination limits

Paginated list endpoints accept `pagination.offset` from 0 through 10,000,
including offsets decoded from `pagination.key`. Larger effective offsets return
HTTP 400 before querying the database. When a key is present, its decoded offset
takes precedence over the explicit offset.

`pagination.limit` remains 1–1,000. Responses omit `next_key` when the next page's
offset would exceed 10,000, even if more records exist. `total`, when requested,
still describes all matching records; a missing `next_key` can indicate the
pagination limit rather than the end of the dataset.

Validator historical powers and NFT collections by account accept the same
`pagination.*` parameters. Send `pagination.limit` to request a page. With
`pagination.reverse=false`, pages are ordered by timestamp or collection name
in ascending order, respectively. A request without pagination parameters
returns the legacy full result during the Scan API rollout. Paginated requests
that set `pagination.count_total=false` receive `total: "-1"`.

## Account transaction history

`GET /indexer/tx/v1/txs/by_account/{address}/history` is intended for historical
replay. The existing `/by_account/{address}` endpoint keeps its frontend
pagination contract.

For a replay target `H`, first wait until
`GET /indexer/block/v1/latest_informative_block_height` reports a height at least
`H`. Then start history without query parameters:

```http
GET /indexer/tx/v1/txs/by_account/init1.../history
```

The response contains `txs` (the same transaction response objects as the legacy
endpoint) and `next_cursor`. Continue using only the opaque cursor:

```http
GET /indexer/tx/v1/txs/by_account/init1.../history?cursor=...
```

Each request returns up to 100 transactions. There are no client pagination or
limit parameters, and no total count. A final response has `next_cursor: null`;
an account with no matching history returns `{"txs":[],"next_cursor":null}`.
There is no client `end_height` parameter. The first request captures the current
informative checkpoint, and the cursor preserves that height and the last
returned position. Keep using the cursor with the same account. Later requests
do not re-read the checkpoint, so advancing indexing does not extend a replay
already in progress. Results can include transactions above your target `H`, up
to the checkpoint captured by the server.

Transactions are **related transactions**, as recorded in `account_transactions`
from addresses in transaction events. This includes recipients and other event
addresses, not just the recorded sender. Addresses absent from those events may
not be represented.

Results are ordered by ascending block height, block index, and transaction ID.
The ID breaks ties for historical rows whose block index is still the migration
default; those ties cannot reconstruct execution order without backfilling the
original indexes. The SQL query uses a height bound and a continuation predicate,
without `OFFSET`, `COUNT`, or joins to blocks and accounts. The existing
account/height and transaction primary-key indexes support its lookups; this
change adds no migration. PostgreSQL query plans and latency should still be
measured on the target data before production replay.

Transaction responses are read at the exact `HASH/HEIGHT` key, trying configured
`BUCKETS` in order and continuing only when the object is not found. Both full and
legacy flat response formats are supported. Missing responses, storage errors,
and invalid response JSON fail the request rather than returning a partial batch.

The informative checkpoint tracks database indexing; response uploads can still
lag. Retry a failed request with the same cursor. Finish any historical backfills
before replay: the fixed checkpoint is not a database snapshot, and filling a
gap behind a cursor after replay starts can cause transactions to be missed.
`next_cursor: null` means the indexed query is exhausted, not proof of chain
coverage. Save the returned cursor only after successfully processing its batch;
retrying a request returns the same batch for unchanged indexed data.

```js
const address = "init1...";
let cursor = null;
do {
  const url = new URL(
    `/indexer/tx/v1/txs/by_account/${address}/history`,
    baseUrl,
  );
  if (cursor) url.searchParams.set("cursor", cursor);

  const response = await fetch(url);
  if (!response.ok) throw new Error(`Query failed: ${response.status}`);
  const batch = await response.json();
  for (const tx of batch.txs) await replay(tx);
  cursor = batch.next_cursor;
} while (cursor !== null);
```

## Validator uptime window

`GET /indexer/validator/v1/validators/{operatorAddr}/uptime` requires a positive
`blocks` value. The effective window is capped at 10,000 blocks and the latest
indexed height before querying block votes or allocating history. Larger values
are accepted and capped; `uptime.total` reports the effective window, while
`recent_100_blocks` contains at most its latest 100 blocks.

## Proposal type catalog

The proposal type catalog query uses `REPOSITORY_COUNT_QUERY_TIMEOUT` (default
`5s`) as its execution deadline. PostgreSQL extracts distinct type names, and
the API retains its existing ordering. Query failures, including timeouts,
return an error rather than a partial catalog.

## Development

To add new routes:

1. Create new handler functions in the appropriate package
2. Add the routes in `routes/routes.go`
3. Import and use the handlers in your routes

### Transaction lookup caller monitoring

For `GET /indexer/tx/v1/txs/{tx_hash}`, the API logs `Transaction lookup requested`
and adds the same caller fields to storage lookup logs, including
`Found latest transaction across all buckets`:

- `caller`: `scan-api` when `X-Scan-Api-Path` is present and nonempty; otherwise `direct`.
- `scan_api_path`: the originating scan API request path, when supplied, without its query string.
- `indexer_path`: the requested indexer path.

The scan API populates `X-Scan-Api-Path` from its own incoming request path on
outbound indexer requests, including transaction detail lookups during list
enrichment. Both services must be deployed for automatic attribution. The header
is monitoring metadata, not authenticated caller identity; `direct` also includes
older scan API instances or proxies that omit the header.
