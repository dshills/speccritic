# SpecCritic eval

This eval answers one question: when SpecCritic reviews a spec whose defects are known, does it find them, and does it leave a sound spec alone?

Use it before and after any change to prompts, chunking, model or effort. A change that only looks better on one hand-picked spec is not evidence.

## Status

The eval has not been run against a model yet. Until it has, and until someone has read the results, treat two things as unconfirmed:

- **The clean specs may not be clean.** They were written to be complete and they pass preflight with no findings, but a model may still find a real gap in one. The first run is the calibration: read every CRITICAL reported on a clean spec, then either fix the spec or accept the finding as a false positive.
- **The labels have not been checked by a second person.** Each defect was seeded on purpose, so it exists by construction. Whether its category, severity and keywords are the best description is a judgment that deserves a second look.

## Running it

```bash
make eval-plan
```

prints the cases and the model that would be used, and spends nothing.

```bash
make eval
```

reviews every case with the configured model. With the defaults that is 8 cases, 3 runs each, 24 reviews, and it costs real money. The model comes from `SPECCRITIC_LLM_PROVIDER` and `SPECCRITIC_LLM_MODEL`, the same as the CLI.

Pass options through `EVAL_FLAGS`:

```bash
make eval EVAL_FLAGS="--runs 5 --effort high"
make eval EVAL_FLAGS="--cases rate-limiter --runs 1"
make eval EVAL_FLAGS="--chunking on --chunk-lines 40"
make eval EVAL_FLAGS="--isolated"
```

Every corpus spec is short enough for a single call, so the chunked path runs only when forced, as in the third line.

`--isolated` adds one spec per single defect. It shows exactly which defect was missed, at about four times the cost. Run `go run ./cmd/speccritic-eval --help` for every option.

To compare two settings, run the eval once with each and compare the two `summary.md` files. The interval beside each rate says how far that rate could move if the same run were repeated; it is not a test of the difference between two runs. As a working rule, do not act on a difference smaller than those intervals, and confirm a larger one by looking at which defects changed in the "By defect" table.

## What is in the corpus

`corpus/` holds four clean specs. Each has a `.defects.json` file listing mutations: small edits that each seed one defect.

| Spec | Lines | Review path it exercises |
|---|---|---|
| `rate-limiter` | 71 | single call |
| `link-shortener` | 79 | single call |
| `job-queue` | 88 | single call |
| `export-service` | 127 | single call, with two defects that span sections |

Every spec is reviewed twice: unchanged (the clean case) and with all six of its mutations applied (the seeded case). That is 24 seeded defects across ten categories. None of them is caught by preflight, so the results measure the model.

A mutation names its edits, the categories that correctly describe the defect, the severity a reviewer should assign, keywords, and where a finding should point. The location is given as text or a section title, not a line number, so labels do not drift when a spec changes. A unit test checks that every edit applies and every anchor resolves.

## How a review is graded

A finding matches a seeded defect when both of these hold:

- it cites a line within two lines of the defect's evidence, and
- it is about the same thing: its category is one the defect accepts, or its text contains one of the defect's keywords.

Location alone does not count, because an unrelated remark about the same line would otherwise earn credit. Several findings may match one defect; they are repeats, not errors.

Grading is deterministic. No model judges another model's output.

## What it reports

`summary.md` in the run's directory gives each rate with its 95% interval.

| Measure | Meaning |
|---|---|
| Defects found | Recall over all seeded defects |
| CRITICAL defects found and reported as CRITICAL | A miss here lets a blocking defect through the gate |
| Category and severity agreement | Among found defects, how many were described as labeled |
| Model findings that match a label | A lower bound on precision; see below |
| Clean runs that reported a CRITICAL | The false-alarm rate that fails a sound spec |
| Verdict agreement | How often repeated runs of one case return the same verdict |
| Cost | Calls, tokens by kind and wall-clock time, from `meta.usage` |

It also lists recall and precision per category, the found rate of each individual defect, and every model finding that matched no label.

A run directory holds `specs/` (what was reviewed), `reports/` (every full report), `results.jsonl` (one graded review per line), `errors.jsonl` and the two summaries. `eval/results/` is not committed.

## Reading the numbers

- **Intervals are wide.** Twenty-four defects over three runs gives 72 observations, so overall recall is known to about plus or minus 10 points at best. The true uncertainty is larger, because three runs on the same defect are not independent observations. Per-category figures rest on a handful of defects each and are for spotting a category that is never found, not for comparing two settings.
- **Precision is a lower bound.** A finding that matches no label counts against it, even when it is a real defect the labels do not list. Read the unmatched findings before quoting the figure.
- **A failed review is not a review that found nothing.** A provider error, a timeout or invalid output goes to `errors.jsonl` and stays out of every rate.
- **The eval measures the tool as shipped.** It calls the same entry point as library callers with the CLI's defaults, preflight included. The one exception is the review cache, which the eval turns off: every review calls the model, so repeated runs measure the model's real spread rather than replaying a stored verdict.

## Reference run

The last full run, on 2026-12-04 with `openai:gpt-6.1-sol` called directly, default effort and 24 reviews, after the gaps in `export-service.md` and `job-queue.md` were closed. Compare a new run against it before trusting a change.

| Measure | Result |
|---|---|
| Defects found | 69/72 (96%) |
| CRITICAL defects found and reported as CRITICAL | 50/60 (83%) |
| Found defects reported at the labeled severity | 59/69 (86%) |
| Model findings that match a label | 139/174 (80%) |
| Clean runs that reported a CRITICAL | 1/12 (8%), on `job-queue` |
| Runs with the verdict the case calls for | 23/24 (96%) |
| Per review | 1.5 calls, about 3,100 cache-write, 2,800 cache-read and 3,200 output tokens, 59 seconds |

The figures were regraded after the grader fix described below; before it, one finding was credited to the wrong defect. The previous run, on 2026-10-06, gave the same figures within a finding or two, so the corpus fixes since then did not move the headline numbers.

Known weak spots in this run:

- Three CRITICAL defects were found every time but never rated CRITICAL: `group-ordering-removed`, `code-uniqueness-unstated` and `concurrency-unspecified`. Ordering and invariant defects tend to be rated WARN.
- The rate limiter's missing key-length bound (`key-unconstrained`, WARN) was not found in any run. Its missing store-failure rule (`store-failure-unspecified`) was found in all 3.
- The one clean-spec CRITICAL was a real wording flaw in `job-queue.md`: `jq-redeliver-1` could be read to redeliver a job at once after a `Nack`, while `jq-redeliver-2` waits `2^attempt` seconds. It now applies only when a lease ends with neither `Ack` nor `Nack`, and the `attempt-limit-not-testable` mutation finds the new wording. A rerun of the job-queue cases then raised another real one, that a store outage during a fifth attempt dead-lettered the job although `jq-fail-2` forbids it, so leases now pause during an outage. The final job-queue-only rerun (6 reviews) found no CRITICAL on the clean spec.
- The grader used to credit some findings to the wrong defect. When a finding's category fit two neighboring defects, it went to the one with the narrower evidence, whatever its words said, and keywords did not match across hyphens. A same-group ordering finding was credited to `attempt-limit-not-testable`, and "Counter-store failures have no defined outcome" to `key-unconstrained`. Keywords now break such ties, and hyphens count as spaces in keywords and findings. Rows of the model comparison below that are not marked * were graded before this fix, so a model's figures there may be off by a finding or two.

Earlier clean-spec CRITICALs pointed at real gaps that are now fixed: in `export-service.md`, no outcome for failed reads or a checksum mismatch, no definition of a session token, undefined record contents and an over-broad `ex-create-3`; in `job-queue.md`, no way to read the dead-letter queue.

## Model comparison

From 2026-12-03 to 2026-12-04 every case was run 3 times (24 reviews) with each of these models through OpenRouter, including the default models of the Anthropic, OpenAI and Gemini providers. Default effort. Cost is what OpenRouter reported (`meta.usage.cost_usd`). Prices are OpenRouter's list prices per million input and output tokens at the time. Rows marked * were graded with the fixed grader described under "Reference run"; the others were graded before it and may be off by a finding or two.

| Model | Price in / out | Defects found | CRITICAL reported as CRITICAL | Clean runs with a CRITICAL | Expected verdict | Failed reviews | $ per review | Seconds per review |
|---|---|---|---|---|---|---|---|---|
| `anthropic/claude-opus-5.5` (Anthropic default) * | $4.00 / $20.00 | 71/72 (99%) | 51/60 (85%) | 0/12 (0%) | 24/24 (100%) | 0 | 0.0861 | 38 |
| `openai/gpt-6.1-sol` (OpenAI default) * | $2.00 / $10.00 | 66/72 (92%) | 49/60 (82%) | 0/12 (0%) | 24/24 (100%) | 0 | 0.0438 | 76 |
| `google/gemini-3.8-flash` (Gemini default) * | $0.83 / $4.13 | 56/72 (78%) | 40/60 (67%) | 0/12 (0%) | 24/24 (100%) | 0 | 0.0429 | 70 |
| `google/gemini-4-carbon` * | $4.00 / $20.00 | 66/72 (92%) | 48/60 (80%) | 0/12 (0%) | 23/24 (96%) | 0 | 0.1989 | 125 |
| `google/gemini-3.1-pro-preview` * | $2.00 / $12.00 | 57/66 (86%) | 40/54 (74%) | 5/9 (56%) | 15/20 (75%) | 4 | 0.2761 | 211 |
| `openai/gpt-6.1-terra` | $1.00 / $5.00 | 67/72 (93%) | 51/60 (85%) | 7/12 (58%) | 17/24 (71%) | 0 | 0.0277 | 74 |
| `deepseek/deepseek-v4-pro-0813` | $0.28 / $4.40 | 47/54 (87%) | 28/42 (67%) | 1/9 (11%) | 17/18 (94%) | 6 | 0.0767 | 183 |
| `deepseek/deepseek-v4.1-flash` | $0.05 / $0.48 | 69/72 (96%) | 42/60 (70%) | 2/12 (17%) | 22/24 (92%) | 0 | 0.0067 | 45 |
| `deepseek/deepseek-v4.1-flash-1017` | $0.02 / $0.20 | 69/72 (96%) | 47/60 (78%) | 5/12 (42%) | 19/24 (79%) | 0 | 0.0071 | 71 |
| `anthropic/claude-haiku-5.5` | $0.10 / $0.50 | 71/72 (99%) | 48/60 (80%) | 5/12 (42%) | 19/24 (79%) | 0 | 0.0058 | 45 |
| `z-ai/glm-5.3-flash` | $0.15 / $0.50 | 65/72 (90%) | 38/60 (63%) | 1/11 (9%) | 22/23 (96%) | 1 | 0.0050 | 70 |
| `google/gemini-3.1-flash-lite` | $0.25 / $1.50 | 37/72 (51%) | 24/60 (40%) | 4/12 (33%) | 20/24 (83%) | 0 | 0.0032 | 4 |
| `openai/gpt-6-luna` | $0.10 / $0.50 | 55/72 (76%) | 42/60 (70%) | 6/12 (50%) | 18/24 (75%) | 0 | 0.0025 | 30 |
| `openai/gpt-oss-120b` | $0.03 / $0.19 | 46/72 (64%) | 33/60 (55%) | 8/12 (67%) | 16/24 (67%) | 0 | 0.0018 | 19 |
| `qwen/qwen3.8-flash` | $0.15 / $0.47 | 40/42 (95%) | 22/35 (63%) | 1/8 (13%) | 14/15 (93%) | 9 | 0.0170 | 404 |

What the numbers say:

- **`anthropic/claude-opus-5.5`, the built-in default, is the most accurate model measured.** It found 71 of 72 seeded defects, rated the most blockers CRITICAL, never failed a clean spec, always returned the expected verdict, and ran fastest of the large models. It costs about twice as much as `gpt-6.1-sol` per review.
- **`openai/gpt-6.1-sol`, the OpenAI default, is the best value for a gate.** It never failed a clean spec and always returned the expected verdict, at half the cost of Opus, but it found fewer defects.
- **`google/gemini-3.8-flash`, the Gemini default, is safe but misses a lot.** It never failed a clean spec and its findings are almost always real, but it missed 16 of 72 seeded defects and rated a third of the blockers below CRITICAL, at the same cost as `gpt-6.1-sol`. A larger Gemini does not change that, as the next point shows.
- **Google's larger models cost far more without beating the defaults.** Gemini 4 replaced the "Pro" name with element names; `google/gemini-4-carbon`, a frontier model, matches `gpt-6.1-sol` on defects found and false alarms at about 4.5 times the cost and 1.6 times the time. `google/gemini-3.1-pro-preview`, the last model named Pro, is the most expensive model measured and the least reliable large one: 4 of 24 reviews failed (3 ran past the 10-minute limit, 1 stayed cut off after three continuation calls) and it raised a CRITICAL on 5 of the 9 clean specs it finished. Both were run on 2026-12-04.
- **`openai/gpt-6.1-terra` rates blockers best of all**, reporting 85% of CRITICAL defects as CRITICAL, but it failed 7 of 12 clean specs. Its false alarms are the edge cases the severity rubric assigns to WARN, such as how failing open interacts with a counter's definition, which it files as CRITICAL. It costs about 63% as much as `gpt-6.1-sol` per review, not half, because each extra CRITICAL adds verification work (45 calls against 36). It was run on 2026-12-04.
- **`deepseek/deepseek-v4-pro-0813` is not worth its cost.** DeepSeek's larger model (there is no V4.1 Pro) costs more per review than `gpt-6.1-sol`, takes two and a half times as long, and found fewer defects than V4.1 Flash. Of its 6 failed reviews, 1 ran past the 10-minute limit and 5 were refused by OpenRouter's in-flight credit limit, a refusal SpecCritic now retries; its rates cover the 18 reviews that finished. It was run on 2026-12-04.
- **`deepseek/deepseek-v4.1-flash` is the best cheap choice**, at about 15% of the baseline's cost. It finds as many defects and gets the expected verdict 92% of the time. It rates fewer real blockers CRITICAL, so a spec that should fail can occasionally pass, and it failed 2 of 12 clean specs.
- **`deepseek/deepseek-v4.1-flash-1017`, the October snapshot, trades false alarms for severity.** It rates blockers almost as well as `gpt-6.1-sol` (78% against 80%) but raised a CRITICAL on 5 of 12 clean specs, against 2 for the original V4.1 Flash. Its list price is under half the original's, yet a review cost slightly more, because the extra CRITICALs add verification calls and it needed a few repairs and continuations (48 calls against about 36). Run on 2026-12-04.
- **`job-queue.md` has a real gap the models keep finding.** All three V4.1 Flash 1017 runs, and one V4 Pro run, flagged that no operation reads the dead-letter queue. They are right: the interface has only `Enqueue`, `Receive`, `Ack` and `Nack`, yet jobs are kept there for 14 days and an acceptance test "finds the job in the dead-letter queue". The spec now has a `DeadLetters()` operation that returns the queue's jobs with named fields. A rerun of the job-queue cases alone with V4.1 Flash 1017 (6 reviews) then found every seeded defect and no CRITICAL on the clean spec, against 3 of 3 before. The rows above predate the fix.
- **`anthropic/claude-haiku-5.5` finds the most defects** and rates severity as well as the baseline, but it failed 5 of 12 clean specs. It suits a review that a person reads more than an automatic gate.
- **`z-ai/glm-5.3-flash` raised the fewest false alarms of the cheap models** but rated many blockers below CRITICAL, and one review failed because its response broke off mid-JSON.
- **`qwen/qwen3.8-flash` is not usable**: 9 of 24 reviews failed (5 responses broke off mid-JSON, 3 ran past the 10-minute limit, 1 was unparseable), it averaged almost 7 minutes a review, and its repair calls made it the most expensive of the cheap models. Its rates cover only the 15 reviews that finished.
- **`openai/gpt-6-luna`, `openai/gpt-oss-120b` and `google/gemini-3.1-flash-lite` miss too much** to be used as the gate. Flash Lite is by far the fastest.

With 12 clean runs per model, the false-alarm rates are wide: a difference of one or two runs is within noise. The results directories were not kept; rerun a model with `make eval EVAL_FLAGS="--llm-provider openrouter --llm-model <id>"`.

## Adding a spec

1. Write `corpus/NAME.md`. Run `speccritic check corpus/NAME.md --preflight-mode only` and revise until it reports nothing.
2. Write `corpus/NAME.defects.json` with an `id` equal to `NAME`. Copy the shape of an existing file. Give every mutation at least one evidence anchor that exists after all of the spec's mutations are applied.
3. Run `go test ./internal/eval`. It fails if an edit does not apply exactly once or an anchor does not resolve.
