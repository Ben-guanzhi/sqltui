# Large files, paging and truncation

sqltui keeps every open table in memory as a `data.Frame`. Three separate
limits govern oversized inputs and outputs; each one is visible instead of
silent.

## 1. Loading files (`--max-bytes`, `--max-rows`)

- `--max-bytes` (default `1 GiB`) is the load threshold for one source.
- `--max-rows` (default `200000`) is the preview window when a source exceeds
  `--max-bytes`.
- **Paged formats** (`csv`, `tsv`, `dsv`) implement the `reader.Paged`
  contract (`OpenPaged` → `NumRows` → `Window(0, n)`). An oversized file opens
  as a bounded preview and the tab name reads
  `name (preview 200000 of 1234567 rows)`; the partial load is never hidden.
- **Non-paged formats** (json, jsonl, parquet, excel, fwf, logfmt, markdown,
  html, sqlite files, compressed files) cannot preview a slice; a source over
  the limit fails with advice: split the file or raise `--max-bytes` (which
  means it will be materialized whole in memory).
- Stdin and http(s) sources are spooled to a local temp file before the size
  check, so the same limits apply.

## 2. Query results (`truncated`)

- `Frame.Truncated` marks a frame assembled from a row set that hit an engine
  or driver row cap (driver `SELECT` limit, `--max-rows`, or a backend's own
  cap). It is separate from `NumRows()`: the frame really holds fewer rows
  than exist.
- `sqltui query` returns `"truncated": true` (and `suggested_action` when it
  capped the result at `--max-rows`, default 200, max 1000). `session`
  responses carry the same flag per query.
- The TUI exporter warns before writing a truncated frame; exports never
  silently drop unseen rows.
- Column/cell guards bound the payload independently: `--max-columns`
  (`TOO_MANY_COLUMNS`) and `--max-cell-bytes` (`CELL_TOO_LARGE`).

## 3. SQL over loaded files

File-mode SQL runs in an in-memory SQLite database; registering a frame
inserts its rows into a table, so memory roughly doubles for the registered
tables. For data that no longer fits this model, connect to the database
server directly (`sqltui query --driver ...` / `sqltui schema`) so filtering,
aggregation and paging happen where the data lives.

## Practical guidance

| Symptom | Action |
|---|---|
| `... over the N-byte load limit ... has no paging support` | split the source, convert to csv/parquet, or raise `--max-bytes` knowingly |
| Tab name says `(preview N of M rows)` | narrow the data at the source; the preview is not the full table |
| `truncated: true` with `suggested_action` | raise `--max-rows` (≤1000) or aggregate/filter the query |
| `TOO_MANY_COLUMNS` / `CELL_TOO_LARGE` | select fewer columns / smaller cells, or raise the guard flag explicitly |
