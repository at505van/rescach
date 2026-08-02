# rescach

A directory-backed cache for JSON HTTP responses. Keys are a SHA-256
digest of the request method, URL and Accept header, so the same
endpoint requested with a different representation is stored separately.

## Quick start

    go build -o rescach .
    ./rescach --dir cache --ttl 10m fetch http://127.0.0.1:9090/status

    $ ./rescach --dir cache --ttl 10m list
    6d1f0c2a...  200  2024-03-01T12:00:00Z  http://127.0.0.1:9090/status

    $ ./rescach --dir cache --ttl 10m get http://127.0.0.1:9090/status
    {"ok":true,"uptime":42}

## Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--dir` | `cache` | Directory holding one JSON file per entry. |
| `--ttl` | `10m` | Lifetime for new entries. Accepts Go durations (`90s`, `1h30m`) or bare seconds (`600`). |
| `--timeout` | `10s` | Upstream timeout for `fetch` and cache misses. |

## Commands

| Command | Behaviour |
| --- | --- |
| `fetch <url>` | Requests the URL, rejects non-JSON bodies, stores the response. |
| `get <url>` | Prints the cached body, fetching and storing it on a miss. |
| `list` | Prints live entries as key, status, stored-at and URL. |
| `evict` | Deletes expired entries and prints the removed count. |

## Notes

Expiry is checked lazily on read, so a stale file disappears the next
time it is requested. Writes go to a temporary file and are renamed into
place, which keeps concurrent readers from seeing partial JSON. Bodies are
capped at 1 MiB and only responses with a valid JSON payload are stored.

## Tests

    go test ./...
