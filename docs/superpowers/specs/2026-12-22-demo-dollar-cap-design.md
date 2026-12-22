# A dollar cap in the laptop demo: design

**Status:** design; carries decision A13 of the [adoption programme](2026-12-22-adoption-programme-design.md).
**Scope:** `hack/demo/`, `charts/agent-factory` (the demo values and one optional metrics store), the quickstart page.

Facts are as of `0249a9b3`, 2026-12-22.

## Conclusion first

The demo is closer than its own page says. It already sends model calls through the model gateway, already keeps the
provider key out of the agent's pod, and already ends on the merge gate's shadow verdict. Two things are missing for a
dollar cap: a place to read usage from, and a price for the model the visitor chose. The factory refuses a dollar limit
without a meter, which is right, so the demo brings a small one.

| | Today | After |
|---|---|---|
| Spending limit | None in dollars | $1 a run, $3 a task, set by one variable |
| Usage store | None | One VictoriaMetrics container, only in the demo |
| Price | Unknown | From a short list, or asked, or "tokens only" said aloud |
| The page about the key | Says runs can read the provider key | Says the gateway holds it, after checking |
| End of the run | Merge verdict | Merge verdict, and what the run cost against its cap |

## D1. The usage store

A single-binary VictoriaMetrics, as the chart's tests already run it
(`charts/agent-factory/tests/metrics-stub.yaml`), becomes a chart template behind `demo.metrics.enabled`: off in `values.yaml`,
on in `values-demo.yaml`. It scrapes only the model gateway's pods, keeps one day, uses an `emptyDir`, and asks for 64 MiB.

- It renders only with `demoValues: true`. A production install with it on fails to render, with a message that points to
  the observability page.
- The tests keep their own copy until they can use the template; then the stub goes. One definition, not two.

## D2. The price

The visitor names a model on an OpenAI-compatible endpoint, so no price can be assumed. In order:

1. `MODEL_PRICE_INPUT`, `MODEL_PRICE_CACHE_READ`, `MODEL_PRICE_OUTPUT`: dollars per million tokens, when set.
2. `hack/demo/prices.yaml`: a short list keyed by host and model name, each with a source link and a date. The script
   prints the price it found and its date, and Enter accepts it.
3. Otherwise it asks, and an empty answer means **tokens only**: the run keeps its token limit, no dollar figure is shown,
   and the closing message says "no dollar cap: no price for `<model>`".

A wrong price gives a wrong cap, so the script never guesses from a similar name. Cache-read price defaults to the input
price when unknown, which can only make the cap stricter. A price is above zero: the factory refuses a zero, so a free model
is "tokens only". The price is written twice from the same answer, because the harness reads its own copy, per alias.

## D3. The cap

`DEMO_MAX_USD`, default `1`, is the limit for one run; a task gets three times that. It sets `tiers.<tier>.runUSD` and `taskUSD` on
every tier. The rules in production apply unchanged once `meter.url` is set: the harness warns at 80 % and stops at the cap, and the
meter revokes the run if it does not.

The default is a guess that ten demo runs will correct: it must be high enough that both seeded issues finish on a
mid-priced model.

**Seeing it work.** `DEMO_MAX_USD=0.02 task demo`, then a new issue, shows a run stop at its cap. The quickstart has it as an
optional last step, with what the room shows.

## D4. The last message

```text
==> ready (412s in all)

  Room page:   http://localhost:8080
  Spending:    capped at $1.00 a run and $3.00 a task
               (deepseek-chat at $0.27 in / $1.10 out per million, checked 2026-12-20)
  Label this issue factory/ready:  https://github.com/you/maku-demo/issues/1

The agents will open a pull request. The merge gate will say on it whether it would have merged:
this type of change is in shadow, so you merge.
```

"Capped at", not "at most": the cap is read after each model response, so a run can pass it by one response.
The model and prices in this example are placeholders, not a recommendation.

## D5. The page tells the truth about both sides

The quickstart's comparison with production is corrected against what the demo installs:

- **Now true in the demo:** the provider key stays with the gateway; dollar caps, when a price is known.
- **Still missing in the demo:** a sandbox (`runc`, banner "Not sandboxed"), confined network access, one GitHub App instead
  of two, public repositories only.

The plan proves the first line on a running demo, by looking for the key in a run pod, before the page changes. The word limit
for a tutorial, 1,500, still applies, so something shorter replaces what is removed.

## Failure cases

| Case | What happens |
|---|---|
| The usage store is not ready | The install step waits for it like the other deployments and fails with its logs |
| The store dies during a run | The meter revokes nothing until the store is back. The harness still stops the run at its dollar cap, and the run's minutes still apply. A run with a dollar cap has **no** token cap to fall back on. The plan checks this live |
| The provider reports no token usage | No cost can be computed, and no token cap can count either: the run's minutes are the limit. The room says "spend unpriced" or nothing, and the issue comment says the usage was not read |
| The release's chart is older than this change | No cap: it has no usage store. The script says so before installing, and again in the last message |
| Upgrade of an existing `.demo/` | The new settings default; nothing saved is lost |

## Acceptance

1. `task demo:check` and the chart render tests pass; a production render with `demo.metrics.enabled` fails.
2. On k3d and on kind, a seeded issue ends with a cost in the room below the cap, and the gate's shadow verdict.
3. With `DEMO_MAX_USD=0.02`, a run stops at its cap and the room says why.
4. With no price, the demo finishes and says there is no dollar cap.
5. The provider key appears in no run pod's environment, files or spec.
6. The demo still takes about 15 minutes.

## Out of scope

A sandbox on a laptop, Grafana in the demo, live prices from a provider's API.
