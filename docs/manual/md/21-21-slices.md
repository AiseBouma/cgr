# slices {#mod-slices}

Generic functions on arrays, as Go's package `slices`. Each one is also a method of every array (and `sortedKeys` and
`sort` of every map, `sorted` and `sort` of every set), which is the usual way to call them: `a.contains(x)` is `slices.contains(a, x)`. See
[Arrays](#arrays) for which element types each one accepts.

{{api:slices}}
