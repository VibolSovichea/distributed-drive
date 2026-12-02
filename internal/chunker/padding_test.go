package chunker

import (
	"fmt"
	"testing"
)

const (
	paddingDataChunks   = 4
	paddingParityChunks = 2
	paddingChunkSize    = 1 << 20
	paddingInlineLimit  = 64 << 10
)

func BenchmarkPadding(b *testing.B) {
	for _, size := range []int64{1 << 10, 10 << 10, 1 << 20, 3 << 20, 100 << 20} {
		layout, err := Plan(size, paddingChunkSize, paddingDataChunks)
		if err != nil {
			b.Fatal(err)
		}

		padded := size
		if size >= paddingInlineLimit {
			padded = 0
			for stripe := range layout.Stripes {
				width := layout.StripeShardLen(stripe)
				padded += int64(paddingDataChunks) * width
				padded += int64(paddingParityChunks) * width
			}
		}

		name := fmt.Sprintf("size=%d/padded=%d", size, padded)
		b.Run(name, func(b *testing.B) {
			b.ReportMetric(float64(padded), "padded-bytes")
			b.ReportMetric(float64(padded)/float64(size), "ratio")
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				if _, err := Plan(size, paddingChunkSize, paddingDataChunks); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
