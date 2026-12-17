# watch {#mod-watch}

Watching files and folders for changes, for tools such as reloaders and build watchers:

```cgr
w := watch.paths([]string{"src", "assets"}, 200)     // look every 200 ms
for ev := w.next() {
	println(ev.kind, ev.path)                         // created, changed or removed
}
```

* A coroutine of its own compares the size and the modification time of every file below the roots at each interval
  (10 ms at least) and sends an `Event` for each difference. Folders whose name starts with a dot, `node_modules` and
  `build` are skipped.
* `next()` waits for the next event (`None` after `stop()`); `events()` gives the channel, for a `select`.
* It polls instead of using the system's notifications: that works the same on every system and in every file system,
  at the price of a little work per interval. It suits thousands of files, not millions.

{{api:watch}}
