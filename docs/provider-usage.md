# API-billed usage (fork)

Fork-only (Icosa2050, see [`FORK.md`](../FORK.md) "Usage seams"). AO estimates
the cost of API-billed DeepSeek work at read time from the tokens it already
records, using the effective-dated DeepSeek price book
(`backend/internal/forkusage/pricebook`). Nothing is stored: a new price
version applies to the next read, including history.

## Commands

| Command | What it prints |
|---|---|
| `ao usage prices [--check deepseek] [--accept <sha>] [--json]`, `ao usage prices auto on\|off` | the price book: versions, rates, last page check |
| `ao usage window [--at <time>] [--next offpeak\|peak] [--json]` | the DeepSeek peak/off-peak window now or at any instant |
| `ao usage report [--days N] [--offset N] [--tz Z] [-p P] [--by session] [--top N] [--fleet]` | the upstream usage report (JSON) with the DeepSeek extension merged under `ext` |
| `ao usage report --by hour [--days N] [--tz Z] [--json] [--fleet]` | DeepSeek usage per UTC hour of day, peak hours marked |
| `ao usage providers enable\|disable pal` | the opt-in local PAL/OpenRouter usage ledger reader (rows in `ao usage report`) |

## How a DeepSeek reply is priced

- **Route.** `deepseek-account` (DeepSeek Harness platform login),
  `deepseek-official` and its alias `deepseek` (API key) draw from the same
  platform wallet at API prices, so all three are priced the same way. Any
  other route is `unknown-route`: tokens shown, cost unknown.
- **Model.** The stored model id is kept as `model`. Retired names resolve
  through the version's aliases (`deepseek-v4-flash` is billed as
  `deepseek-flash` from the 2026-09-10 version on) and the resolved name is
  `billedAs`. An id the version does not list is `unknown-model`; a row stored
  without a model has `modelMissing: true` and `unknown-model`. Nothing is
  guessed by model family.
- **Price version.** Each reply uses the version whose effective range
  contains its window instant. Replies before the first evidenced version are
  `no-price-evidence` (tokens shown, cost unknown). A report row never spans
  two versions.
- **Window instant** (our rule; DeepSeek does not specify one): the reply
  time, except that a request whose start lies in the other window than its
  reply is priced by its request start. The DeepSeek parser records the
  request start (`requestStartedAt` in the event's provider usage JSON) from
  the last `request/context` frame before the reply, so retries use the
  attempt that produced the reply. Rows ingested before that change have no
  request start: a reply landing within 5 minutes after a window edge is
  priced by reply time and counted in `boundaryTokens`, with
  `windowBasis.reply-time-unverified`.
- **Peak/off-peak.** Peak is Mon-Fri 01:00-04:00 and 06:00-10:00 UTC,
  except Chinese public holidays (Beijing dates). Make-up working weekends are
  off-peak (literal reading of the price page, flagged as an assumption). A
  weekday in a year without a transcribed holiday calendar is priced peak (an
  upper bound) and warned about.
- **Math.** tokens x rate per component (cache hit, cache miss, output),
  each rounded half-up to nano-USD; totals are sums of rounded components.

## `ao usage report` merge contract

The CLI reads `GET /api/v1/usage/report` exactly as before, then
`GET /api/v1/usage/fork/report-ext?days&offset&tz&projectId` from the same
host.

- Upstream keys stay as the daemon sent them. Each row (period mode) or
  session row (`--by session`) with DeepSeek events gains an `ext` object:
  `billedAs`, `routes`, `priceVersions`, `billingStatuses`, `events`,
  `pricedEvents`, `pricebookCostNanos`, `peakListCostNanos`,
  `catalogCostNanos`, `replacedCatalogCostNanos`, `effectiveCostNanos`,
  `boundaryTokens` (and `windowBasis` in period mode).
  `effectiveCostNanos` = the row's upstream `costNanos` minus the catalog
  estimate of the events the price book priced, plus their price-book cost,
  so events the price book did not price (another route, an unknown model)
  keep their catalog cost.
- The report gains a top-level `ext`: the report-ext answer with
  `status: "ok"`. It carries `pricedRows[]` (per period, harness, model,
  speed, route, price version and billing status, with `peak` and `offPeak`
  buckets), `sessionRows[]`, `sessionModels{sessionId: [...]}` (every model a
  session used, most tokens first, with `costBasis` `pricebook`, `catalog`,
  `mixed` (price book for the DeepSeek events it priced, catalog for the rest)
  or `none`), `hours[]`, `totals`, `peakRule`, `priceVersions`,
  `windowRule`, `boundaryRule`, `priceBook` and `warnings`.
- Rows are ranked by `ext.effectiveCostNanos` where they have priced DeepSeek
  events and by upstream `costNanos` otherwise: session rows always, period
  rows with `--top N`. A DeepSeek account-route row the upstream catalog
  leaves unpriced therefore still ranks. With `--top` the CLI re-reads the
  upstream report without `top` and truncates itself; `ext.rankedBy` says
  so. `--fleet` does the same per host, every read going to that host.
- The merge replaces catalog costs with price-book costs, so both reads must
  describe the same events. report-ext reads its DeepSeek events and the
  upstream report events in one read transaction and returns `snapshot`:
  every upstream row key (period rows and session rows) with the event count
  and `costNanos` the upstream report shows over that snapshot. The CLI merges
  only when the report it read has the same window and every row matches the
  snapshot (no row missing on either side; with a `top`-truncated report only
  the rows it has are compared). Otherwise (ingestion or a day/hour rollover
  between the reads) it re-reads both, the report first, up to 3 times, and
  then reports `ext.status: "error"` with the upstream answer unchanged.
- A daemon without report-ext (HTTP 404): `ext: {"status": "unsupported"}`.
  Any other failure: `ext: {"status": "error", "reason": ...}`. Neither fails
  the command.
- `catalogCostNanos` is upstream's stored estimate (the LiteLLM catalog,
  peak-only and blind to the account route); `pricebookCostNanos` is the
  windowed read-time price; `peakListCostNanos` prices the same replies at
  peak list rates. The desktop Usage page still shows the catalog cost.

## PAL / OpenRouter rows (PAL usage ledger)

With `ao usage providers enable pal` (default off) report-ext reads the PAL
fork's local ledger (one line per billed OpenRouter call, with OpenRouter's
own `usage.cost`) and the CLI adds PAL rows to the report. Off, or with no
ledger directory, there are no PAL rows and `ext.pal.status` is `disabled`
or `no-ledger`. Nothing is sent and no key is read.

Rows added to the upstream arrays (`rows` in period mode, `sessionRows` with
`--by session`) have the upstream row shape with `harness: "pal"`,
`speed: "unknown"`, `model` = the model PAL asked for (an OpenRouter slug or
`@preset/<slug>`), `inputTokens` = prompt minus cached, `cacheReadTokens` =
cached, `outputTokens` = completion, `costNanos` = the summed provider cost
(the per-component cost fields are 0) and `ext`:

| `ext` field | Meaning |
|---|---|
| `source` | `pal-ledger` |
| `costBasis` | `provider-reported` |
| `billingStatus` | `provider-reported`, `partial` or `cost-missing` (a call without `cost_usd`) |
| `attribution` | session rows: `ao-session` (the call carried `AO_SESSION_ID`) or `outside-ao` (`sessionId: ""`) |
| `bucket`, `client` | outside-AO session rows: `PAL / outside AO` and the MCP client kind `claude`, `codex` or `unknown` |
| `servedModels` | the models OpenRouter answered with (a preset resolves to a concrete model) |
| `costComponents` | `total-only` |
| `reasoningTokens`, `costMissingEvents`, `errorEvents`, `byokEvents` | counts |
| `outsideAo` | period rows: the part without an AO session |
| `effectiveCostNanos` | the rank (= `costNanos`) |

They rank with every other row (session rows always, period rows with
`--top`), so PAL spend counts towards a session's rank; unattributed spend is
never spread over sessions. `ext.pal` (schema 1) carries:

- `status` (`ok`, `disabled`, `no-ledger`, `error`), `reason`, `provider:
  "openrouter"`, `harness: "pal"`, `currency: "USD"`;
- `scan`: `dir` (shown as `~/...` under the home directory, else
  `.../<last element>`; never an absolute path), `from`, `until`,
  `lastCallAt` and `stats` (`monthDirs`, `files`, `lines`, `calls`,
  `duplicates`, `partialLines`, `malformedLines`, `oversizedLines`,
  `unsupportedLines`, `oversizedFiles`, `unreadableFiles`,
  `budgetSkippedFiles` (one read opens at most 512 MB), `noGenerationId`,
  `noKeyId`);
- `rows[]`, `sessionRows[]` (the source of the merged rows), `models[]` (per
  requested model, presets included: `preset`, `served[]` by served model,
  `inAo`, `outsideAo`), `sessionCosts{sessionId: usage}` and `totals`
  (`inAo`, `outsideAo`, `outsideAoByClient`). Usage objects have `events`,
  `pricedEvents`, `promptTokens`, `cachedTokens`, `completionTokens`,
  `reasoningTokens`, `costNanos`, `costMissingEvents`, `errorEvents`,
  `byokEvents`;
- `reconciliation`: `rule` and `keys[]`, one per OpenRouter key id seen in
  the ledger or the key reading. A key with the reading (`status:
  "reconciled"`, `fetchedAt`) has `periods[]` for the UTC `day`, `week`
  (from Monday) and `month` at `fetchedAt`: `keyUsageUsd` (OpenRouter's
  number), `keyUsageNanos`, `ledgerCalls`, `ledgerCostNanos`,
  `ledgerCostMissingCalls`, `coveredNanos` = min(ledger, key),
  `uncoveredNanos` = key minus covered (spend the ledgers read here do not
  explain: other hosts, other tools), `ledgerExceedsKeyNanos` and
  `ledgerPartial` (fleet: a host's ledger was not scanned back to the period
  start, so the ledger side may be low). Other keys
  (a rotated key, another machine group's key) are `no-key-reading` with no
  periods. The reading is the one provider polling holds (`ao usage limits`
  refreshes it when `openrouter` polling is on); its age does not matter,
  since both sides are counted up to `fetchedAt`. Covered and uncovered are
  views of the key's spend, never added to the PAL rows.

`--fleet` asks each host for its calls (`palCalls=1`; each host then scans
back to the start of the current UTC week and month even without a key
reading of its own), de-duplicates them by
`(keyId, generationId)` in host order (a shared ledger directory counts once;
each host's `ext.pal.fleetDuplicates`), rebuilds each host's PAL rows from
the calls it keeps, and adds a top-level `pal`: `hosts`, `duplicates`,
`totals` and one `reconciliation` per key over every host's calls against
the newest reading of that key, from any host, including one without a
ledger (`readOn`, `ledgerHosts`). Calls without a `generation_id` cannot be
de-duplicated and count once per host that has them (`noGenerationId`).

## `ao usage report --by hour`

24 buckets, one per UTC hour of the day, summed over the window (default 7
days; the window is in UTC whatever `--tz` says). Each bucket has events,
cache-hit, cache-miss and output tokens, the windowed cost and its peak and
off-peak parts. `peakHour` marks hours inside the weekday peak ranges;
replies in those hours on weekends and holidays are still off-peak, which the
peak/off-peak split shows. A reply is bucketed by its window instant (see
above). `--tz` only adds a local-time column (`display` in JSON). Every label
uses one offset, the zone's offset at the window's last instant
(`displayOffsetAt`, `displayUtcOffset`), even when a DST switch falls inside
the window or on that date. `--json` gives:

```json
{"by":"hour","provider":"deepseek","days":7,"since":"...","until":"...",
 "windowsTimeZone":"UTC","displayTimeZone":"Europe/Berlin","displayOffsetAt":"...","displayUtcOffset":"+01:00",
 "windowRule":"...","boundaryRule":"...","peakRule":{"version":"...","weekdays":["Mon","Tue","Wed","Thu","Fri"],"utcRanges":[["01:00","04:00"],["06:00","10:00"]],"excludeHolidays":"cn"},
 "priceVersions":["deepseek-2026-09-10"],
 "hours":[{"hour":0,"utc":"00:00","display":"01:00","peakHour":false,"events":12,
           "cacheHitTokens":0,"cacheMissTokens":0,"outputTokens":0,
           "peak":{"events":0,"cacheHitTokens":0,"cacheMissTokens":0,"outputTokens":0,"costNanos":0},
           "offPeak":{"events":12,"...":"..."},
           "pricedEvents":12,"pricebookCostNanos":120000000,"peakListCostNanos":240000000,
           "catalogCostNanos":null,"catalogPricedEvents":0}, "... 24 entries ..."],
 "totals":{"events":0,"...":"..."},"priceBook":{"version":"...","source":"embedded","stale":false,"warnings":[]},"warnings":[]}
```

The keys above are stable (schema 1); new keys may be added.

## Reference numbers

The golden fixture `backend/internal/forkusage/reportext/testdata/deepseek-30d-sample.csv`
is an anonymized real 30-day sample (2,140 DeepSeek Harness replies, reply
times, routes, models and token counts only). Priced with windows it costs
$21.67; at peak-only rates $36.03; about 82 % of its tokens ran off-peak.
