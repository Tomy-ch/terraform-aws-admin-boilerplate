# xerrors

Wraps `github.com/cockroachdb/errors` and provides error operations that carry a stack trace.

## What it wraps

`github.com/cockroachdb/errors`

## Notes

- Every error created through this package carries a stack trace
- `StackTrace(err)` returns the `%+v` representation (including the stack when one is attached), and an empty string when `err` is `nil`
- For consistency, use this package's `Is` / `As`, not `errors.Is` / `errors.As`
- Create and wrap errors with `New` / `Wrap` / `Join`, not `fmt.Errorf`
  (`Join` combines several errors). To embed values in a message, format it with `fmt.Sprintf` first and pass the result to `Wrap`.
  `forbidigo` prohibits `fmt.Errorf`.
- In production code, `New` appears only in **package-level `var` declarations** (never in a function body).
  Declare a sentinel once (`var errXxx = New("...")`) and attach dynamic context where the error occurs, as `Wrap(errXxx, ctx)`.
  Callers and tests then identify the error with `Is`, not by matching its message.
  This repository's static checks enforce this convention. `_test.go` files are exempt;
  creating ad hoc errors for injection there is a legitimate use.
- When attaching an apperror sentinel to an original error, prefer `Join(sentinel, err)` (or `Join(sentinel, Wrap(err, "context"))` when
  context is needed) over flattening it with `Wrap(sentinel, err.Error())`.
  The original error's type and stack then stay in the chain, reachable with `Is` / `As`.
  - Exception: do not `Join` when the original error may contain sensitive information (a URL with a query or userinfo, for example).
    Redact the message, then `Wrap(sentinel, <redacted-string>)`, and do not propagate the raw error.
  - Note (deliberate type erasure): `Wrap(sentinel, err.Error())` **deliberately removes** the original error's type from the chain,
    so downstream `Is` / `As` can no longer reach that type. Before changing an existing normalizer from `Wrap` to `Join`,
    check every predicate that inspects the result. A predicate that depends on **not matching** the original type
    changes behavior silently when `Join` re-exposes the type (for example, a tx retry predicate that reads the SQLSTATE of a `*pgconn.PgError`).
    Keep `Wrap` when the type erasure is deliberate.
