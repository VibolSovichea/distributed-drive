package chunker

import (
	"fmt"
)

// BlockSize is the boundary that final-stripe shard sizes are rounded up to
// (ADR-03). A 4 KiB block matches the smallest common storage block and keeps
// the padding bounded.
const BlockSize int64 = 4 << 10

type Layout struct {
	ChunkSize int64

	DataChunks int

	Total int64

	Stripes int

	// DataInLast is the number of data shards that carry bytes in the final
	// stripe. It may be smaller than DataChunks when the tail is small.
	DataInLast int

	// TailShardLen is the on-disk width of every shard in the final stripe. It
	// is equal to ChunkSize when the final stripe is full, smaller when the
	// final stripe was shrunk, and zero for an empty file.
	TailShardLen int64
}

func Plan(total, chunkSize int64, k int) (Layout, error) {
	if k < 1 {
		return Layout{}, fmt.Errorf("chunker: %d data chunks cannot form a stripe", k)
	}
	if chunkSize < MinSize {
		return Layout{}, fmt.Errorf("chunker: a chunk size of %d is below the minimum of %d",
			chunkSize, MinSize)
	}
	if total < 0 {
		return Layout{}, fmt.Errorf("chunker: a file of %d bytes cannot exist", total)
	}

	l := Layout{ChunkSize: chunkSize, DataChunks: k, Total: total}
	if total == 0 {
		return l, nil
	}

	perStripe := chunkSize * int64(k)
	l.Stripes = int((total + perStripe - 1) / perStripe)

	tail := total - int64(l.Stripes-1)*perStripe
	l.TailShardLen = tailShardLen(tail, chunkSize, k)
	l.DataInLast = int((tail + l.TailShardLen - 1) / l.TailShardLen)

	return l, nil
}

func tailShardLen(tail, chunkSize int64, k int) int64 {
	if tail <= 0 {
		return 0
	}
	if tail >= chunkSize*int64(k) {
		return chunkSize
	}

	perShard := (tail + int64(k) - 1) / int64(k)
	width := roundUp(perShard, BlockSize)
	if width > chunkSize {
		width = chunkSize
	}
	if width < 1 {
		width = 1
	}
	return width
}

func roundUp(n, block int64) int64 {
	if block <= 0 {
		return n
	}
	return (n + block - 1) / block * block
}

func (l Layout) Splitter() (*Splitter, error) {
	s, err := NewSplitter(l.ChunkSize)
	if err != nil {
		return nil, err
	}
	plan := l
	s.layout = &plan
	return s, nil
}

func (l Layout) DataShardCount() int {
	if l.Total <= 0 || l.ChunkSize <= 0 || l.Stripes <= 0 {
		return 0
	}
	return (l.Stripes-1)*l.DataChunks + l.DataInLast
}

func (l Layout) StripeOf(shard int) (stripe, index int) {
	if l.DataChunks < 1 {
		return 0, 0
	}
	return shard / l.DataChunks, shard % l.DataChunks
}

func (l Layout) DataShardAt(shard int) (stripe, index int, ok bool) {
	if shard < 0 || shard >= l.DataShardCount() {
		return 0, 0, false
	}
	stripe, index = l.StripeOf(shard)
	return stripe, index, true
}

func (l Layout) DataShardsInStripe(stripe int) int {
	switch {
	case stripe < 0 || stripe >= l.Stripes:
		return 0
	case stripe < l.Stripes-1:
		return l.DataChunks
	default:
		return l.DataInLast
	}
}

func (l Layout) DataShardSize(stripe, index int) int64 {
	if l.ChunkSize <= 0 || l.DataChunks < 1 {
		return 0
	}
	if index < 0 || index >= l.DataChunks {
		return 0
	}

	used := l.DataShardsInStripe(stripe)
	if index >= used {
		return 0
	}

	if stripe == l.Stripes-1 {
		if index == used-1 {
			return l.LastDataShardSize()
		}
		return l.TailShardLen
	}
	return l.ChunkSize
}

func (l Layout) StripeShardLen(stripe int) int64 {
	if stripe < 0 || stripe >= l.Stripes {
		return 0
	}
	if stripe == l.Stripes-1 {
		return l.TailShardLen
	}
	return l.ChunkSize
}

func (l Layout) ParityShardSize(stripe int) int64 { return l.StripeShardLen(stripe) }

func (l Layout) LastDataShardSize() int64 {
	if l.Total <= 0 || l.ChunkSize <= 0 || l.Stripes <= 0 || l.DataInLast <= 0 {
		return 0
	}

	perStripe := l.ChunkSize * int64(l.DataChunks)
	tail := l.Total - int64(l.Stripes-1)*perStripe
	return tail - int64(l.DataInLast-1)*l.TailShardLen
}
