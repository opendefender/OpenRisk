# Release gate exceptions

A release gate that is not green on a candidate can be excused, for a short time and by a named
person, with a file in this folder. `scripts/release/verify-rc.mjs` reads every file here
(#1613, #233) from a committed tree (`--ref`, default `HEAD`), never from the working tree: an
exception counts once it is committed, and the output names the commit that added it. This
README is the only file it skips.

## Format

File name: `<gate>-<YYYY-MM-DD>.md`, where `<gate>` is a family id of
[`release/gates.yaml`](../gates.yaml) or `staging-verified`, and the date is the day the
exception was filed (UTC). The body holds these five lines, each once:

```text
gate: e2e
reason: Firefox/WebKit run nightly only; the Chromium suite passed on this SHA.
approver: @github-login
expires: 2026-12-20
follow-up: #664
```

| Field | Rule |
|---|---|
| `gate` | Equals the gate in the file name. |
| `reason` | Why shipping with this gate unmet is accepted. |
| `approver` | The GitHub login of the person who accepts it, `@name`. |
| `expires` | `YYYY-MM-DD`, at most 14 days after the filing date. Valid through that day (UTC). |
| `follow-up` | The issue that closes the gap, `#<number>`. |

Any other text in the file (a title, context, links) is ignored.

## What the verifier does with it

- A gate that is green on the candidate is PASS; its exceptions are not read.
- A gate that is not green is EXCUSED by a well-formed exception that has not expired, and the
  output names the approver, the expiry and the follow-up issue.
- An exception that has expired, lacks a field, gives one twice, has a filing date in the future,
  or expires more than 14 days after filing excuses nothing: the gate is FAIL unless another
  exception is valid, and the output lists the bad file and why in either case.
- An exception naming no required gate is reported as a warning and excuses nothing.

An exception is not tied to one SHA: it covers every candidate verified before it expires. To
extend one, file a new exception with a new date. Do not edit the old file: it is the record.
