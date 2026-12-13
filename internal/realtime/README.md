# realtime

The api's realtime node: the browser's WebSocket at
`/api/v1/realtime/connection` on Centrifuge (rho-kit's
`realtime/centrifuge`). The cores and modules write an event into the
outbox in the transaction of a change; the relay hands it to `Publisher`,
which publishes it on the node. An event carries identifiers, the browser
refetches; browsers never publish. Typing and presence skip the outbox.

| Path | Holds |
|---|---|
| `realtime.go` | `Server`, the realtime part of `serve`: the node, its token check and the connection's life |
| `tokens.go` | `Tokens` and `Handler`: the connection tokens of `getRealtimeToken`, signed for a session or an API key, with the channels of a key limited to them |
| `realtimepolicy.go` | who may connect, refresh and subscribe (`subscribeRule`): a connection bound to its session or key, a person's own topics and the conversations they read |
| `heads.go` | the head topics of a person's large conversations: following, trimming and ending them as membership changes, within `MaxHeadTopics` |
| `realtimelimits.go` | the keyed limits of subscriptions and messages (`Limiter`) |
| `publishing.go`, `telling.go` | `Publisher`, the outbox relay's: each event on its topic, to a conversation's members and followers, to every admin, and the recovery of missed ones |
| `realtimemessages.go`, `reconnecting.go` | an account's events (a disabled account is disconnected, a changed one reconnects) and the drain of connections at shutdown |
| `presence.go`, `watching.go`, `appearance.go` | presence and typing on the node (`LivePublisher`), the replicas' states and watch lists (`StatesBus`), and appearing offline from notify (`Appearance`) |
| `realtimetest/` | what its tests share: a signing key for the tokens |

Only the composition root (`internal/app`) builds it; it knows chat,
identity and notify, and no module.
