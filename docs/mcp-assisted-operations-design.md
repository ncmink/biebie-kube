# MCP assisted operations (design only)

Status: **Not implemented in Phase 1.9** — observe-only grants remain the only executable mode.

## Access modes

| Mode | Phase |
|------|-------|
| **Observe** | Shipped — read-only MCP tools via safe export |
| **Assisted operations** | Future — proposals only, never auto-execute |

## Proposal capabilities (future)

Each capability is a separate grant opt-in and must target a resource inside namespace and permission scope:

- Restart / scale Deployments and StatefulSets
- Restart DaemonSet, delete Pod, suspend/resume/trigger CronJob
- Cordon/uncordon Node
- Argo CD sync/refresh, Rollout promote/pause/abort/retry
- Propose YAML edits (no apply through MCP)

## Execution rules (future)

1. MCP clients emit **proposals** only.
2. Biebie Kube shows a **one-time approval** UI bound to grant id, session epoch, cluster, namespace, kind, name, UID, action, parameters, expiry.
3. Reuse existing `policy.Service`, GitOps guards, production confirmations, and resource freshness checks.
4. **MCP clients cannot approve their own proposals.**
5. No generic kubectl, exec, port-forward, or apply via MCP.

## Non-goals

Unattended production mutations, provider-side approval, remote MCP execution.