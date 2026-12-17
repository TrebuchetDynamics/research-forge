# External services

ResearchForge keeps heavyweight services optional.

- `rforge service check grobid` reads `RFORGE_GROBID_URL`.
- `rforge service check opensearch` reads `RFORGE_OPENSEARCH_URL`.
- `rforge service check qdrant` reads `RFORGE_QDRANT_URL`.
- `rforge service check r-metafor` reads `RFORGE_RSCRIPT_PATH`.

`service start` and `service stop` are deferred until local runtime ownership is designed.

## Wigolo web search (adapter only)

Start a trusted local [Wigolo daemon](https://github.com/KnockOutEZ/wigolo/blob/71c2d61e6cedb1f77109a4446748f2322f841f5a/docs/rest-api.md) separately with `wigolo serve`.
Set `RFORGE_WIGOLO_URL=http://127.0.0.1:3333` in the host environment.
Use HTTP with a literal loopback IP and explicit port, without credentials,
extra path, query or fragment. If authentication is enabled, supply
`RFORGE_WIGOLO_TOKEN` through the host environment only.

Internal adapters call `research.NewWebService().WebSearch(ctx, query)`.
Missing or invalid configuration returns `wigolo_unavailable`; correct the URL
and construct the service again. There is no public CLI or MCP command, daemon
launch or health probe. See [outbound data and caching](outbound-api-data-flow.md#wigolo-web-search).
