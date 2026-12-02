# Final-stripe padding benchmark

Recorded with:

```sh
go test ./internal/chunker/ -run '^$' -bench BenchmarkPadding -benchtime=1x
```

The benchmark uses the V1 layout: `K=4` data chunks, `M=2` parity chunks,
`chunk_size=1 MiB`, a 4 KiB final-stripe block boundary (ADR-03), and the
default 64 KiB inline threshold (D-2). "Padded total" is the on-disk bytes of
the data and parity shards. Inline objects bypass erasure coding, so their
padded total is just the object size.

| Object | Inline | Data shards | Parity | Padded total | Ratio |
| ---: | :---: | ---: | ---: | ---: | ---: |
| 1 KiB | yes | 1 KiB | 0 | 1 KiB | 1.00x |
| 10 KiB | yes | 10 KiB | 0 | 10 KiB | 1.00x |
| 1 MiB | no | 1 MiB | 512 KiB | 1.5 MiB | 1.50x |
| 3 MiB | no | 3 MiB | 1.5 MiB | 4.5 MiB | 1.50x |
| 100 MiB | no | 100 MiB | 50 MiB | 150 MiB | 1.50x |

The 1 MiB and 3 MiB rows are single-stripe objects whose tails are split
across four shards; the old uniform layout stored 4 MiB of data and 2 MiB of
parity for both. The 100 MiB row is 25 full stripes and is unchanged. Objects
below 64 KiB avoid shard files entirely through SQLite inlining.
