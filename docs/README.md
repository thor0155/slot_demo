# Slot Demo system documentation

English | [繁體中文](README.zh-TW.md)

This directory describes each subsystem of Slot Demo: what it is responsible for, where its boundaries are, and why it is designed the way it is. There is one document per system; reading them in order is recommended.

| Document | Contents |
|---|---|
| [00-overview.md](00-overview.md) | System overview: architecture, service split, data ownership, communication, ports |
| [01-auth-service.md](01-auth-service.md) | Auth service: registration, email verification, login, TOTP two-factor authentication, JWT |
| [02-game-service.md](02-game-service.md) | Game service: slot engine, round states against platform's wallet, round records, realtime push |
| [03-payment.md](03-payment.md) | Payment service: virtual credit top-ups, mock payment flow, callback signature checks, crediting through platform with retries |
| [04-admin-service.md](04-admin-service.md) | Admin service: admin accounts and roles, member management, wallet adjustments, live monitoring |
| [05-game-client.md](05-game-client.md) | Game client (Cocos Creator): the slot game, opened by the platform site |
| [06-admin-web.md](06-admin-web.md) | Admin web (React) |
| [07-protocol.md](07-protocol.md) | API conventions and the WebSocket realtime protocol |
| [08-infrastructure.md](08-infrastructure.md) | Infrastructure: docker-compose, data stores, Kubernetes and CI plans |
| [09-security.md](09-security.md) | Security design summary |
| [10-platform.md](10-platform.md) | Platform service (phase 4.5): player wallet and ledger, round settlement, seamless wallet API, game catalog and announcements |
| [11-platform-web.md](11-platform-web.md) | Platform web (React) and game launch (phase 4.6) |
| [12-accounting.md](12-accounting.md) | Accounting and reports (phase 5; platform reports in 5.3, payment reports and reconciliation in 5.4): GGR and NGR from platform's ledger, cash reports and reconciliation in payment, finance pages in admin |
| [13-provider-integration.md](13-provider-integration.md) | Provider integration (phase 4.6.4): onboarding a game provider, the signed provider API, what a provider may reach |

Development process:

| Document | Contents |
|---|---|
| [code-review-guidelines.md](code-review-guidelines.md) | Code review guidelines, shared by people and Claude; CI reads them from the base branch |
| [github-actions-guide.md](github-actions-guide.md) | GitHub Actions and the Claude Code workflows ([繁體中文](github-actions-guide.zh-TW.md)) |
| [protobuf-go-guide.md](protobuf-go-guide.md) | Protobuf tools for Go: protoc and its plugins, buf (commands, configuration, dependencies), this project's setup ([繁體中文](protobuf-go-guide.zh-TW.md)) |
| [infisical-guide.md](infisical-guide.md) | The cluster's secrets: what Infisical and External Secrets Operator are, the project's design, the flows of first setup, k8s:apply, uploading and renewing, everyday tasks and troubleshooting ([繁體中文](infisical-guide.zh-TW.md)) |
| [monitoring-guide.md](monitoring-guide.md) | Using the monitoring: what a deployment sets up, writing and testing the alert rules with promtool, checking alerts on the cluster, dashboard queries (PromQL), adding or changing a dashboard, searching the logs (LogQL), following a request with its trace (TraceQL) ([繁體中文](monitoring-guide.zh-TW.md)) |

> This project is a technical demo that uses **virtual credits** only. No real money is involved; payments implement a mock flow only (see [03-payment.md](03-payment.md)).

Each document exists in English (`*.md`) and Traditional Chinese (`*.zh-TW.md`). When you change one, update the other in the same change.
