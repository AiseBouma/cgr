# logging {#mod-logging}

One line per message, with the time and the level, on stderr or in a file:

```cgr
logging.info("listening on port " + strings.itoa(port))     // 2026-11-23 17:40:01.123 INFO  listening on port 8080
logging.debug("only shown at level debug")
logging.setLevel("debug")?            // or CGR_LOG=debug in the environment
logging.toFile("server.log")?         // appended; toStderr() goes back
if e := result.err() {
	logging.error(e)
}
logging.fatal("cannot go on")         // logs and stops the program with exit code 1
```

* The levels are `debug`, `info`, `warn` and `error`; `off` writes nothing. The level starts as `CGR_LOG` says (default
  `info`). `enabled(level)` tells whether a level is written (to skip building an expensive message).
* The module is called `logging` because `log` is a function in `math`. Messages are text: build them with `+` or
  `fmt.sprintf`. Workers can log at the same time; lines do not get mixed.

{{api:logging}}
