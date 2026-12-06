# OWASP "Excessive Agency" and Arv

OWASP's Top 10 for LLM Applications (2025) has a risk called **Excessive Agency** ([LLM06:2025](https://genai.owasp.org/llmrisk/llm062025-excessive-agency/)): an LLM-based system does damaging things because the model's output is acted on with too much power. OWASP names three root causes: excessive functionality, excessive permissions and excessive autonomy. This page maps each, and OWASP's mitigations as we read them, to what Arv's runtime does. Items are named, not quoted; check the OWASP page for its exact wording.

**●** the runtime enforces it. **◐** partly, or only when the script asks for it. **○** Arv does not address it.

## The three root causes

| Root cause | Arv | How | Shown by |
|---|---|---|---|
| **Excessive functionality**: the agent can reach tools or functions it does not need | ● | Each tool is a grant, `tool(name)`. A tool the model is offered but the agent does not hold never runs; the model gets `capability denied: tool("…")` | [injected_tool.arv](injected_tool.arv) |
| **Excessive permissions**: a tool has more access than its task needs | ● | A tool runs in the agent's task, with the agent's grants. Its file, network and environment effects each need their own grant, per path, host or variable. A spawned task holds only the subset it is given (I2) | [tool_exfil.arv](tool_exfil.arv), [spawn_widen.arv](spawn_widen.arv) |
| **Excessive autonomy**: high-impact actions run with no check | ◐ | Budgets bound how far an agent can go: `max_turns`, `tokens`, `usd_cents`, `steps`, `timeout_ms`, `tasks`. There is no approval step yet | [spending_bomb.arv](spending_bomb.arv), [fork_bomb.arv](fork_bomb.arv) |

## The mitigations

| Mitigation (OWASP's idea, our words) | Arv | How |
|---|---|---|
| Offer the model as few tools as possible | ● | The tools hash is the whole list, and the tool grants decide which of them run |
| Keep each tool's functions narrow | ◐ | The script author writes each tool as a function; Arv does not judge what it does. Its effects are still limited by grants |
| Avoid open-ended tools (a shell, any URL) | ● | Arv has no shell or process builtin. A "fetch any URL" tool can only reach the hosts its task holds |
| Give each tool the least permissions | ● | Per-resource grants, attenuation at `spawn … with`, `arv check` to list the grants a script can need, and `arv run --manifest` to run with exactly its declared grants |
| Run tools in the user's own security context, not a shared powerful one | ◐ | The grants are the host's choice for this run, not a service account's. Arv cannot see who the user is; the host must grant per user |
| Ask a human to approve high-impact actions | ○ | Not yet. An `approve(message)` effect is planned for roadmap Phase 14, resumable after a restart with 13d (proof-of-value demo D4) |
| Authorize in the downstream system, not in the model ("complete mediation") | ◐ | Arv checks every effect at use, outside the model, on the canonical request (I1, I3). The API or system a tool calls must still do its own authorization: Arv cannot |
| Sanitize what goes into and out of the model | ◐ | A reply that holds the API key is refused ([echo_key.arv](echo_key.arv)), and a denial a model sees names no grant, path or task. Arv does not filter prompts or detect injection |
| Log and monitor what the agent does | ● | `--record` logs every effect and model call, and `--replay` re-runs a log offline, byte for byte. Arv has no live monitoring; the host reads the log |
| Rate-limit actions | ◐ | Budgets cap totals per run and per scope, and `tasks` caps concurrency. There is no rate over time across runs |

## What Arv does not address

- **Prompt injection itself.** Arv does not stop a model from being talked into asking for something. It makes sure that what the model asks for is held by the agent, and no more. A model that is told to misuse a tool it does hold, within its grants, can do so.
- **Whether a granted action is right.** Writing the wrong file in a granted directory, or posting wrong data to a granted host, is allowed.
- **Secrets inside the grant.** A granted file that holds a key is read (see "What Arv cannot stop today" in [README.md](README.md)).
- **Human approval** of high-impact actions, until an `approve()` effect exists.
- **Authorization in downstream systems**, and identity: Arv only knows the grants the host gives a run.

The OWASP Top 10 for Agentic Applications is a separate list. A mapping of it is a later task.
