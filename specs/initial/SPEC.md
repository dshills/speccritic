SpecCritic — CLI Specification

1. Purpose

SpecCritic is a CLI tool that evaluates software specifications (SPEC.md) as formal contracts and determines whether they are:
	•	complete,
	•	internally consistent,
	•	unambiguous,
	•	testable,
	•	and safe to implement.

It is designed to run before planning, and repeatedly during spec refinement, by either a human or a coding agent.

SpecCritic does not design solutions.
SpecCritic does not generate plans.
SpecCritic identifies defects in the specification itself.

⸻

2. Core Philosophy

A specification is invalid if:

Two competent engineers could implement it differently and both believe they followed it.

SpecCritic assumes:
	•	Specs define what must be true, not how to do it
	•	Vague language is a defect, not a style issue
	•	Unverifiable requirements are invalid requirements
	•	Missing failure modes are bugs
	•	Silence is ambiguity

SpecCritic behaves like a hostile contract lawyer, not a collaborator.

⸻

3. Non-Goals (Phase 1)
	•	No code review
	•	No plan review
	•	No browsing or repo inspection
	•	No speculative “best practices”
	•	No rewriting the spec wholesale
	•	No implementation suggestions beyond minimal corrective examples

⸻

4. Intended Workflow

Human + Agent Loop
	1.	User writes or updates SPEC.md
	2.	Coding agent runs:

speccritic check SPEC.md


	3.	If issues exist:
	•	Agent either:
	•	revises the spec directly, or
	•	asks the user targeted clarification questions
	4.	Repeat until SpecCritic verdict is acceptable
	5.	Only then does the agent generate a plan

SpecCritic is designed to be cheap to run and safe to loop.

⸻

5. CLI Interface

Command

speccritic check SPEC.md [flags]

Flags

Flag	Description
--format	json (default) or md
--out	Write output to file instead of stdout
--context <file>	Optional grounding documents (architecture notes, glossary, constraints)
--profile <name>	Specification profile: general (default), backend-api, regulated-system, event-driven or combined
--glossary <file>	Project glossary (also SPECCRITIC_GLOSSARY); default: .speccritic/glossary.md in the spec's directory or the nearest parent, up to the repository root
--no-glossary	Use no project glossary (also SPECCRITIC_NO_GLOSSARY)
--strict	Forbid unstated assumptions
--fail-on <level>	Exit non-zero if verdict ≥ level
--severity-threshold	Minimum issue severity to emit
--patch-out <file>	Emit suggested minimal spec edits as diff
--patches <mode>	on (default): ask the model for patches; off: leave them out
--effort <level>	Reasoning effort passed to the model; default is the provider's
--temperature	Accepted and ignored; current models do not take a sampling temperature
--structured-output <mode>	auto (default): the provider enforces the review JSON schema where the model allows it; off: the schema is only described in the prompt
--verify <mode>	auto (default): one more call confirms, downgrades or rejects each CRITICAL finding from the model before the verdict is computed; a rejection is applied only when its quoted counter-evidence is in the spec; off: no verification
--no-cache	Neither read the review from the review cache nor store it there (also SPECCRITIC_NO_CACHE)
--max-tokens	Hard cap for response
--llm-provider <name>	anthropic, openai, gemini or openrouter (also SPECCRITIC_LLM_PROVIDER); default anthropic
--llm-model <id>	Model id for the provider (also SPECCRITIC_LLM_MODEL); default is the provider's: claude-opus-5-5, gpt-6.1-sol, gemini-3.8-flash or openai/gpt-6.1-sol. A model id containing "/" selects openrouter
--offline	Fail if no LLM configured
--verbose	Execution tracing
--debug	Dump redacted prompt

Exit Codes

Code	Meaning
0	Spec acceptable
2	Spec invalid per --fail-on
3	Input error
4	LLM/provider error
5	Invalid model output


⸻

6. Input Handling

SPEC Input
	•	Markdown or plain text
	•	Line numbers must be preserved
	•	Sections, headings, and numbered requirements should be detected when present

Context Files (Optional)

Used only for grounding, never inference.

Examples:
	•	glossary.md
	•	constraints.md
	•	regulatory notes
	•	architecture overview

If context is referenced in critique, it must be cited explicitly.

⸻

7. Redaction

Before sending input to the LLM:
	•	Redact secrets (keys, tokens, passwords)
	•	Replace with [REDACTED]
	•	Preserve semantic shape

Enabled by default.

⸻

8. Output: Canonical JSON Schema (v1)

Top-Level Structure

{
  "tool": "speccritic",
  "version": "v0.3.8",
  "input": {
    "spec_file": "SPEC.md",
    "spec_hash": "sha256:...",
    "context_files": [],
    "profile": "general",
    "strict": true
  },
  "summary": {
    "verdict": "INVALID",
    "score": 61,
    "critical_count": 3,
    "warn_count": 6,
    "info_count": 4
  },
  "issues": [],
  "questions": [],
  "patches": [],
  "meta": {
    "model": "provider:model"
  }
}

meta.effort records the --effort level when one was set. meta.verification records the second look at CRITICAL findings: status, counts of findings checked, confirmed and downgraded, and each rejected finding with the spec text that answers it. meta.synthesis records, for a chunked review, how many findings synthesis merged and each finding it retracted. meta may also carry two optional fields. dropped_findings counts model findings left out by local validation. suppressed_findings counts model findings the profile rules out, such as SCOPE_LEAK inside the plan section of a combined document. usage totals the LLM calls behind the report: calls, repair_calls, continuation_calls, truncated_responses, schema_enforced_calls, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, retried_requests, cost_usd (present only when the provider reports a cost, which only OpenRouter does), call_duration_ms and wall_duration_ms. usage is omitted when the review made no LLM call. version is the SpecCritic version that produced the report, the same string `speccritic --version` prints. meta.cache records the review cache: hit is false for a review that was just stored and true for one served from the cache, with key and stored_at.


⸻

9. Verdicts

Verdict	Meaning
VALID	Spec is internally consistent and testable
VALID_WITH_GAPS	Spec usable but requires clarification
INVALID	Spec cannot be safely implemented

Rules:
	•	Any CRITICAL issue → verdict ≥ INVALID
	•	Verdict logic must be deterministic

⸻

10. Issue Model

{
  "id": "ISSUE-0012",
  "severity": "CRITICAL",
  "category": "NON_TESTABLE_REQUIREMENT",
  "title": "Performance requirement is not measurable",
  "description": "The spec requires the system to be 'fast' without defining metrics or conditions.",
  "evidence": [
    {
      "path": "SPEC.md",
      "line_start": 47,
      "line_end": 48,
      "quote": "The system must provide fast responses."
    }
  ],
  "impact": "Implementations cannot be verified or compared.",
  "recommendation": "Define concrete latency targets and measurement conditions.",
  "blocking": true,
  "tags": ["acceptance", "performance"]
}

Severity
	•	INFO
	•	WARN
	•	CRITICAL

Categories (Phase 1)
	•	NON_TESTABLE_REQUIREMENT
	•	AMBIGUOUS_BEHAVIOR
	•	CONTRADICTION
	•	MISSING_FAILURE_MODE
	•	UNDEFINED_INTERFACE
	•	MISSING_INVARIANT
	•	SCOPE_LEAK
	•	ORDERING_UNDEFINED
	•	TERMINOLOGY_INCONSISTENT
	•	UNSPECIFIED_CONSTRAINT
	•	ASSUMPTION_REQUIRED

⸻

11. Questions Model

Questions are blocking clarification requests, not suggestions.

{
  "id": "Q-0005",
  "severity": "CRITICAL",
  "question": "What are the acceptable latency bounds for this endpoint?",
  "why_needed": "The requirement is currently non-testable.",
  "blocks": ["REQ-004"],
  "evidence": [
    {
      "path": "SPEC.md",
      "line_start": 45,
      "line_end": 48,
      "quote": "The system must be fast."
    }
  ]
}

Rules:
	•	Questions must be minimal
	•	No “would you like to…” phrasing
	•	If unanswered, implementation is unsafe

⸻

12. Patches (Optional)

SpecCritic may propose minimal textual corrections, never rewrites.

Example:

- The system must be fast.
+ The system must respond within 250ms p95 under normal load.

Rules:
	•	Patches must be additive or minimally substitutive
	•	Every patch must reference a specific issue
	•	Patches are advisory, not authoritative
	•	The model gives the line range a patch replaces and the new text of those lines; the replaced text (before) is copied from the spec locally. A before supplied by the model is still accepted
	•	--patches off (also SPECCRITIC_PATCHES) leaves patches out of the requested output and the report; completion patches are unaffected

⸻

13. Scoring

Deterministic scoring:
	•	Start: 100
	•	−20 per CRITICAL
	•	−7 per WARN
	•	−2 per INFO
	•	Clamp at 0

Score exists for CI gating, not ego.

⸻

14. Profiles

Built-In Profiles (v1)
	•	general (default)
	•	backend-api
	•	regulated-system
	•	event-driven
	•	combined: general rules, for a document that holds a specification and its implementation plan under a heading named Plan or Implementation plan. SCOPE_LEAK is not reported for implementation detail inside the plan section, and any such finding the model raises is left out and counted in meta.suppressed_findings. SCOPE_LEAK in the requirements is still reported
	•	(Future) davin-go-spec

Profiles define:
	•	Required sections
	•	Forbidden ambiguity
	•	Domain-specific invariants

Profiles are rules, not preferences.

Project Glossary
	•	A project glossary is a Markdown file at .speccritic/glossary.md, found in the spec's directory or the nearest parent up to the repository root (the first directory holding .git), or named with --glossary
	•	Each term is a list item starting with one or more bold terms, optionally "(also: …)" aliases, then a definition
	•	Preflight counts every acronym in a term or alias as defined
	•	The model sees the redacted glossary in a <project_glossary> block ahead of the context files and is told to treat its terms as defined and a term and its aliases as one concept
	•	input.glossary names the glossary a review used and input.glossary_hash identifies its content; --no-glossary uses none; web checks never read a glossary from the server's filesystem
	•	An incremental rerun cannot reuse a previous report made with a different glossary, or with none when one is in use

⸻

15. Strict Mode

When --strict is enabled:
	•	No inferred behavior
	•	Silence = ambiguity
	•	All assumptions must be flagged
	•	Any assumption required to implement → CRITICAL

Additionally:
	•	SpecCritic must label uncertain findings with tags += ["assumption"]
	•	Severity capped only by impact, not confidence

⸻

16. LLM Interaction Contract

Output Rules
	•	JSON only
	•	Must match schema
	•	No prose outside JSON

Prompt Must Include
	•	Spec with line numbers
	•	Context files (clearly delimited)
	•	Profile rules
	•	Explicit anti-hallucination rules
	•	Severity rubric: a rule, typical causes and examples for CRITICAL and WARN, a rule for INFO, and a tie-breaker (could a team write the code and its tests from the spec alone?); strict mode overrides it
	•	Search rule: before reporting a term, interface, state, limit or failure behavior as undefined or missing, search the whole spec and the context documents; a conflicting second definition is a CONTRADICTION

Validation
	•	Strict JSON parse
	•	Schema validation, applied one finding at a time: a finding that fails is dropped, the rest are kept, and the number dropped is reported in meta.dropped_findings
	•	Evidence line bounds validation
	•	Evidence quote verification: each quote is looked up in the spec; evidence is moved to where its quote is (tag evidence-reanchored); an issue none of whose quotes is in the spec is tagged evidence-unverified and, if CRITICAL, lowered to WARN (tag severity-downgraded); an issue with no evidence is dropped; quotes are replaced by the exact spec text; the model is asked for a short anchor phrase, and a located quote on a range of five lines or fewer is replaced by the full text of those lines
	•	Output brevity: titles under ten words; description, impact, recommendation and why_needed a sentence or two each; question ids are not requested from the model
	•	Issue and question IDs, bookkeeping tags and the evidence path are assigned locally, not taken from the model
	•	One retry allowed with repair prompt, used only when a response holds nothing usable
	•	A response cut off at the output cap after at least one complete finding is continued, not retried: the complete findings are kept and only the remainder is requested, up to three continuation calls

Review cache
	•	A finished review is stored under the user cache directory (or SPECCRITIC_CACHE_DIR), keyed by a SHA-256 hash of everything that shapes it: the system prompt and spec prefix sent (redacted spec, context files, preflight findings), the original spec hash, provider and model, effort, max tokens, structured output, verification, profile, strict mode, severity threshold, preflight and chunking settings (not chunk concurrency), and a hash of the running executable
	•	A run whose key matches a stored entry younger than 30 days returns that review with no LLM call; meta.cache.hit is true and meta.usage is absent
	•	Reviews whose CRITICAL verification failed are not stored; incremental reruns neither read nor write the cache
	•	Entries are written to a temporary file and renamed into place; a corrupt or unreadable entry is a miss; entries past their age are removed when a new one is written
	•	--no-cache disables both reading and writing

⸻

17. Architecture (Go)

Suggested Packages

cmd/speccritic
internal/spec
internal/context
internal/redact
internal/profile
internal/llm
internal/schema
internal/review
internal/render
internal/patch

Data Flow
	1.	Read spec + contexts
	2.	Redact
	3.	Line-number
	4.	Load profile
	5.	Build prompt
	6.	Call LLM
	7.	Validate JSON
	8.	Score + verdict
	9.	Emit output

⸻

18. Testing Requirements

Unit Tests
	•	Redaction correctness
	•	Line-number integrity
	•	Schema validation failures
	•	Deterministic scoring
	•	Patch diff correctness

Golden Tests
	•	Known bad spec → expected CRITICAL findings
	•	Known good spec → VALID verdict

Integration Test
	•	Mock LLM provider
	•	Validate CLI behavior end-to-end

⸻

19. Security & Privacy
	•	No telemetry by default
	•	No prompt logging unless --debug
	•	Redaction always applied before LLM call

⸻

20. Acceptance Criteria (Phase 1)

SpecCritic is complete when:
	•	It reliably flags non-testable requirements
	•	It detects contradictions within the spec
	•	It produces actionable clarification questions
	•	It can gate CI via exit codes
	•	It can be run repeatedly without drift
	•	It improves downstream planning quality measurably

⸻

21. Relationship to PlanCritic

SpecCritic is authoritative.
PlanCritic is derivative.

The intended chain is:

SPEC.md
   ↓
SpecCritic (is this a valid contract?)
   ↓
PlanCritic (does the plan honor the contract?)
   ↓
Implementation

That chain is rare. That’s the edge.

