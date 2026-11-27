# MCP setup (Cursor / Claude Code / Remote HTTP)

Biebie Kube must be **running** with **Allow new grants** enabled under **Settings → Agent Access**.

## Connecting an AI agent

1. Open **Settings → Agent Access** (`Agents` tab).
2. Click **Connect agent** to open the 4-step setup wizard:
   - **Step 1 — Agent**: Pick a preset (`Cursor`, `Claude Code`, `Codex`, `Gemini CLI`, `Grok`, or `Custom agent`), customize the display name, and select `Local stdio` or `Remote HTTP`.
   - **Step 2 — Scope**: Choose an active Kubernetes cluster and explicit namespaces (with production acknowledgement when sharing a production cluster).
   - **Step 3 — Permissions**: Choose a safe preset or select individual read-only resource permissions (`Pods`, `Deployments`, `Services`, etc.). Cluster-scoped inventory (`Nodes`) requires explicit opt-in. Secrets and mutations are never exposed.
   - **Step 4 — Review**: Choose access duration, acknowledge privacy boundaries, and click **Create access**.
3. Copy the generated setup:
   - **Local stdio**: Click **Copy client configuration** to copy the `mcpServers` JSON snippet (`--grant mcp_…`), or inspect the agent later under **Agents → Permissions → Copy client config**.
   - **Remote Streamable HTTP**: Copy the public endpoint and the one-time `rmcp_…` bearer credential immediately (stored hashed-at-rest and never shown again unless rotated).

## Helper binary (`Local stdio`)

| Platform | Path |
|----------|------|
| macOS app bundle | `BiebieKube.app/Contents/MacOS/biebie-kube-mcp` |
| Windows install dir (NSIS) | `biebie-kube-mcp.exe` beside `biebie-kube.exe` |
| Linux deb/rpm/arch | `/usr/local/bin/biebie-kube-mcp` |
| Development | `biebie-kube/bin/biebie-kube-mcp`, built by `wails3 dev` (or `wails3 task common:build:mcp-helper DEV=true`) |

The helper and the desktop must come from the same channel: a release helper reads grants from `biebie-kube/mcp`, a development helper from `biebie-kube-dev/mcp`. `biebie-kube-mcp --print-data-dir` prints the directory a helper reads, and **Settings → Agent Access** reports a mismatch.

## Cursor (`mcp.json`)

```json
{
  "mcpServers": {
    "biebie-kube": {
      "command": "/Applications/BiebieKube.app/Contents/MacOS/biebie-kube-mcp",
      "args": ["--grant", "mcp_REPLACE_WITH_GRANT_ID"]
    }
  }
}
```

## Claude Code

```bash
claude mcp add --transport stdio biebie-kube \
  -- /Applications/BiebieKube.app/Contents/MacOS/biebie-kube-mcp --grant mcp_REPLACE_WITH_GRANT_ID
```

Verify paths against [Cursor MCP docs](https://docs.cursor.com/context/model-context-protocol) and your Claude Code `mcp` subcommand help.

## Remote MCP (optional)

Loopback Streamable HTTP defaults to **`http://127.0.0.1:17890/mcp`** (disabled until enabled under **Settings → Agent Access → Connections → Remote MCP**, or enabled during the **Connect agent** wizard).

- Click **Tunnel setup** in the **Connections** tab for step-by-step manual publication instructions via **Tobiro** or an external HTTPS tunnel (`cloudflared`, Tailscale Funnel, etc.).
- Authenticate remote clients with a transport-bound **remote bearer** (`rmcp_…`), never the local stdio grant token file.
- You can rotate or revoke a remote bearer independently under **Agents → Permissions**, or revoke the underlying access grant to terminate both local and remote access immediately.
- See [`mcp-remote-transport-design.md`](mcp-remote-transport-design.md) and [`mcp-remote-e2e-checklist.md`](mcp-remote-e2e-checklist.md) for architecture and verification details.

## Limitations

- Same OS user processes can read grant token files; revoke grants when done.
- No export when the desktop is closed (`desktop_unavailable`).
- The Linux AppImage and Windows MSIX packages do not include the helper yet.