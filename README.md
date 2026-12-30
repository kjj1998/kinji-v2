# kinji

A personal expense tracker that records each payment as it happens.

```mermaid
flowchart LR
    phone(["📱 iPhone Shortcut"]) -->|bank SMS| ingest["<b>Ingest</b><br/>checks and stores it"]
    ingest -->|full message| events[("capture_events")]
    ingest -->|event ID| queue[["Enrich queue"]]
    events -.->|stuck events| sweeper["<b>Sweeper</b><br/>runs every hour"]
    sweeper -.->|event ID| queue
    queue --> enrich["<b>Enrich</b><br/>turns it into a payment"]

    classDef lambda fill:#dbeafe,stroke:#2563eb,color:#1e3a8a
    classDef store fill:#dcfce7,stroke:#16a34a,color:#14532d
    classDef outside fill:#f3f4f6,stroke:#6b7280,color:#1f2937
    class ingest,sweeper,enrich lambda
    class events,queue store
    class phone outside
```

Blue boxes are Lambdas, and green ones hold data. Dotted arrows are the rescue path for events that got
stuck.

## How each part works

- [Ingest](docs/components/ingest.md): receives and stores messages
- [Enrich queue and sweeper](docs/components/queue-and-sweeper.md): gets every stored message to enrich
- [Enrich](docs/components/enrich.md): turns a bank message into a payment
- [iPhone app](ios/README.md): reviews payments on the phone

[docs/design.md](docs/design.md) records why things were built this way.
