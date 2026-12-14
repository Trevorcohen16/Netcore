# Contributing

Thanks for helping build Netcore.

## Issues
- Search existing issues first.
- Describe the operational problem, not only a proposed implementation.
- Include vendor/model/firmware details when relevant.
- Never include customer data, credentials, SNMP communities, or private topology diagrams.

## Pull requests
- Keep changes focused and explain the problem being solved.
- Add tests for behavior changes.
- Update documentation and configuration examples.
- Do not introduce remote configuration or command execution without security review.
- Include migration and rollback notes for schema changes.

## Development

```bash
cp .env.example .env
docker compose up -d db
cd backend
go test ./...
go run ./cmd/netcore-api
```

Use clear imperative commit messages, for example: feat(api): add site inventory endpoint.
