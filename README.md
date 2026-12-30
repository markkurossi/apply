# Apply

<p align="center">
  <img src="apply.png" width="320">
</p>

Apply is a minimalist LLM agent harness implemented in Go, built
around an embedded [R6RS
Scheme](https://github.com/markkurossi/scheme) compiler and bytecode
VM. Inspired by the _Harness as a Language (JAZ)_ architecture, Apply
replaces rigid orchestration pipelines with a programmable Scheme core
where LLM invocations act as first-class runtime primitives
(`invoke`). Prompts, tool calls, and interaction history live as
inspectable S-expressions inside the environment—enabling
tail-recursive agent loops, dynamic subagent spawning, and full
programmatic control over execution with minimal overhead.

## TODO

 - [ ] sexpr reader providing closing ')'s

## Tool result envelope

``` json
{
  "ok": true,
  "result": "..."
}
```

``` json
{
  "ok": false,
  "error": {
    "category": "...",
    "message": "...",
    "location": {},
    "hint": "..."
  }
}
```
