# Remote MCP manual integration checklist (post P2-7d)

Use a **disposable** cluster and a **dedicated** Cloudflare tunnel. Do not use production credentials or customer clusters.

| # | Step | Pass |
|---|------|------|
| 1 | Enable Remote MCP; listener on `http://127.0.0.1:17890/mcp` | |
| 2 | Unauthenticated MCP request rejected | |
| 3 | Authenticated initialize succeeds | |
| 4 | `tools/list` succeeds | |
| 5 | Allowed read-only tool calls succeed | |
| 6 | Unauthorized namespace/kind rejected | |
| 7 | Tobiro Published Service origin probe reaches loopback | |
| 8 | Public HTTPS requests reach listener (user tunnel) | |
| 9 | Grok Bot connects with remote bearer | |
| 10 | Grok reads only granted data | |
| 11 | Rotation invalidates prior bearer | |
| 12 | Revocation blocks further calls | |
| 13 | Disabling Remote MCP stops listener | |
| 14 | Cursor stdio helper still works | |

Record actual results below (date, app build, tunnel hostname, outcome notes).