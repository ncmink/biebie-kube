# MCP setup (Cursor / Claude Code)

Biebie Kube must be **running** with Agent Access enabled under **Settings → AI → Agent Access**. Create a **grant** with explicit resource permissions (contract v2). Each grant gets an id like `mcp_…` and a token file under your config directory — not the raw token in the UI.

## Helper binary

| Platform | Path |
|----------|------|
| macOS app bundle | `BiebieKube.app/Contents/MacOS/biebie-kube-mcp` |
| Windows install dir | `biebie-kube-mcp.exe` beside `biebie-kube.exe` |
| Development | `biebie-kube/bin/biebie-kube-mcp` after `wails3 task common:build:mcp-helper` |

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

## Limitations

- Same OS user processes can read grant token files; revoke grants when done.
- No export when the desktop is closed (`desktop_unavailable`).
- Linux desktop builds are unsupported for the helper in Phase 1.