package compress

import (
	"bytes"
	"fmt"
	"os"
	"time"
)

// Result summarizes the output and metrics of a sticker compression run.
type Result struct {
	Data            []byte        `json:"-"`
	Format          string        `json:"format"`
	Ext             string        `json:"ext"`
	MIME            string        `json:"mime"`
	Animated        bool          `json:"animated"`
	OriginalBytes   int           `json:"original_bytes"`
	CompressedBytes int           `json:"compressed_bytes"`
	OriginalWidth   int           `json:"original_width"`
	OriginalHeight  int           `json:"original_height"`
	Width           int           `json:"width"`
	Height          int           `json:"height"`
	OriginalFrames  int           `json:"original_frames"`
	Frames          int           `json:"frames"`
	Passes          int           `json:"passes"`
	Elapsed         time.Duration `json:"elapsed"`
}

// SavedBytes returns how many bytes were saved (>= 0).
func (r *Result) SavedBytes() int {
	if r == nil || r.OriginalBytes <= r.CompressedBytes {
		return 0
	}
	return r.OriginalBytes - r.CompressedBytes
}

// SavedPercent returns the percentage reduction in [0, 100).
func (r *Result) SavedPercent() float64 {
	if r == nil || r.OriginalBytes <= 0 || r.CompressedBytes >= r.OriginalBytes {
		return 0
	}
	return float64(r.OriginalBytes-r.CompressedBytes) * 100.0 / float64(r.OriginalBytes)
}

// SummaryLine formats a compact one-line compression report for badges and toasts.
func (r *Result) SummaryLine() string {
	if r == nil {
		return ""
	}
	frameTag := ""
	if r.Animated {
		frameTag = fmt.Sprintf(" · %d→%d帧", r.OriginalFrames, r.Frames)
	}
	return fmt.Sprintf("%s → %s (-%.0f%%) · %d×%d%s",
		FormatBytes(int64(r.OriginalBytes)),
		FormatBytes(int64(r.CompressedBytes)),
		r.SavedPercent(),
		r.Width, r.Height,
		frameTag,
	)
}

func isGIFHeader(data []byte) bool {
	return len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")))
}

// CompressBytes sniffs the input image/GIF bytes and runs the appropriate compression pipeline.
func CompressBytes(raw []byte, opts Options) (*Result, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty image data")
	}
	start := time.Now()
	var res *Result
	var err error
	if isGIFHeader(raw) {
		res, err = compressGIFPipeline(raw, opts)
	} else {
		res, err = compressStaticPipeline(raw, opts)
	}
	if err != nil {
		return nil, err
	}
	res.Elapsed = time.Since(start)
	return res, nil
}

// CompressFile reads path and runs CompressBytes.
func CompressFile(path string, opts Options) (*Result, []byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	res, err := CompressBytes(raw, opts)
	if err != nil {
		return nil, nil, err
	}
	return res, raw, nil
}
