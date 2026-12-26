# kinji

A personal expense tracker that records each payment as it happens.

```
iPhone Shortcut
      |
   [ingest] ---> capture_events table
      |                |
 enrich queue <--- [sweeper]   queues events that got stuck
      |
   [enrich]        still to document
```

## How each part works

- [Ingest](docs/components/ingest.md): receives and stores messages

[docs/design.md](docs/design.md) records why things were built this way.
