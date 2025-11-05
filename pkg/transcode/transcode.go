package transcode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/semaphore"

	"github.com/reixxen/ffwave/pkg/log"
)

type Format byte

const (
	HLS Format = iota
	OGG
)

func (f Format) Ext() string {
	switch f {
	case HLS:
		return "m3u8"
	case OGG:
		return "ogg"
	default:
		return fmt.Sprintf("unknown_%d", f)
	}
}

type TranscodeResult struct {
	Bitrate    string
	OutputPath string
	Err        string
	Success    bool
}

type Transcoder struct {
	mu         sync.Mutex
	maxWorkers int64
	Format     Format
}

func NewTranscoder(format Format) *Transcoder {
	return &Transcoder{
		Format:     format,
		maxWorkers: 2,
	}
}

func (t *Transcoder) Transcode(ctx context.Context, inputFile, outputDir, baseName string) (success, fail []TranscodeResult) {
	var defaultBitrates = []string{"128k", "192k", "256k", "320k"}

	logger := log.LoggerFromContext(ctx).With(
		slog.Any("workers", t.maxWorkers),
		slog.String("file", inputFile),
	)

	bitrate, err := ffprobe(inputFile)
	bitrates := defaultBitrates
	if err != nil {
		logger.Warn("Cannot probe bitrate, using default", slog.String("error", err.Error()))
	} else {
		bitrates = adjustBitrates(bitrate, defaultBitrates)
	}

	sem := semaphore.NewWeighted(t.maxWorkers)
	g, ctx := errgroup.WithContext(ctx)

	logger.Info("Starting transcode", slog.Any("bitrates", bitrates))

	for _, br := range bitrates {

		if err := sem.Acquire(ctx, 1); err != nil {
			break
		}

		g.Go(func() error {
			logger := log.LoggerFromContext(ctx).With(
				slog.String("file", inputFile),
				slog.String("bitrate", br),
			)

			defer sem.Release(1)

			bitrateDir := filepath.Join(outputDir, br)
			if err := os.MkdirAll(bitrateDir, 0755); err != nil {
				t.appendResult(&fail, TranscodeResult{Bitrate: br, Err: err.Error()})
				logger.Error("Failed to create output dir", slog.String("error", err.Error()))
				return nil
			}

			outputFile := filepath.Join(bitrateDir, fmt.Sprintf("%s_%s.%s", baseName, br, t.Format.Ext()))
			args, err := t.buildFFmpegArgs(inputFile, outputFile, br)
			if err != nil {
				t.appendResult(&fail, TranscodeResult{Bitrate: br, Err: err.Error()})
				logger.Error("Failed to build ffmpeg args", slog.String("error", err.Error()))
				return nil
			}

			start := time.Now()
			if err := ffmpeg(ctx, args); err != nil {
				t.appendResult(&fail, TranscodeResult{Bitrate: br, Err: err.Error()})
				logger.Error("ffmpeg failed", slog.String("error", err.Error()))
				return nil
			}

			if ctx.Err() != nil {
				_ = os.Remove(outputFile)
				t.appendResult(&fail, TranscodeResult{Bitrate: br, Err: "context canceled"})
				logger.Warn("Context canceled after transcode")
				return nil
			}

			elapsed := time.Since(start)
			t.appendResult(&success, TranscodeResult{Bitrate: br, OutputPath: outputFile, Success: true})
			logger.Info("Transcoded successfully", slog.Duration("duration", elapsed))
			return nil
		})
	}
	_ = g.Wait()

	if t.Format == HLS && len(success) > 0 {
		if err := generateMasterPlaylist(outputDir, baseName, success); err != nil {
			logger.Error("Failed to create master playlist", slog.String("error", err.Error()))
		} else {
			logger.Info("Master playlist created")
		}
	}
	return success, fail
}

func (t *Transcoder) appendResult(list *[]TranscodeResult, r TranscodeResult) {
	t.mu.Lock()
	defer t.mu.Unlock()
	*list = append(*list, r)
}

func (t *Transcoder) buildFFmpegArgs(inputFile, outputFile, bitrate string) ([]string, error) {
	codec := "aac"
	if t.Format == OGG {
		codec = "libvorbis"
	}
	args := []string{"-i", inputFile, "-y", "-c:a", codec, "-b:a", bitrate, "-ac", "2"}
	switch t.Format {
	case HLS:
		segmentPattern := outputFile[:len(outputFile)-5] + "_%03d.ts"
		args = append(args,
			"-f", "hls",
			"-hls_time", "10",
			"-hls_list_size", "0",
			"-hls_segment_filename", segmentPattern,
		)
	case OGG:
		args = append(args, "-f", "ogg")
	default:
		return nil, fmt.Errorf("unsupported format: %d", t.Format)
	}
	args = append(args, outputFile)
	return args, nil
}

func generateMasterPlaylist(outputDir, baseName string, results []TranscodeResult) error {
	var buf bytes.Buffer
	buf.WriteString("#EXTM3U\n")
	buf.WriteString("#EXT-X-VERSION:3\n")

	for _, r := range results {
		if !r.Success {
			continue
		}
		br := r.Bitrate
		bitrateInt, _ := parseBitrate(br)
		buf.WriteString(fmt.Sprintf("#EXT-X-STREAM-INF:BANDWIDTH=%d,NAME=\"%s\"\n", bitrateInt, br))
		relPath := filepath.Join(br, filepath.Base(r.OutputPath))
		buf.WriteString(relPath + "\n")
	}

	masterPath := filepath.Join(outputDir, fmt.Sprintf("%s_master.m3u8", baseName))
	return os.WriteFile(masterPath, buf.Bytes(), 0644)
}

func ffmpeg(ctx context.Context, args []string) error {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start ffmpeg: %w", err)
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg error: %s", stderr.String())
	}
	return nil
}

// --- ffprobe helpers ---

type probeInfo struct {
	Format struct {
		BitRate string `json:"bit_rate"`
	} `json:"format"`
}

func ffprobe(file string) (int, error) {
	cmd := exec.Command("ffprobe", "-v", "error", "-show_format", "-of", "json", file)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("ffprobe error: %w, output: %s", err, out.String())
	}

	var info probeInfo
	if err := json.Unmarshal(out.Bytes(), &info); err != nil {
		return 0, fmt.Errorf("invalid ffprobe JSON: %w", err)
	}

	br, err := strconv.Atoi(info.Format.BitRate)
	if err != nil {
		return 0, fmt.Errorf("invalid bitrate value: %w", err)
	}
	return br, nil
}

func parseBitrate(bitrate string) (int, error) {
	if len(bitrate) == 0 {
		return 0, errors.New("empty bitrate")
	}
	unit := bitrate[len(bitrate)-1]
	mult := 1
	num := bitrate
	switch unit {
	case 'k':
		mult = 1000
		num = bitrate[:len(bitrate)-1]
	case 'M':
		mult = 1000000
		num = bitrate[:len(bitrate)-1]
	}
	v, err := strconv.Atoi(num)
	if err != nil {
		return 0, fmt.Errorf("invalid bitrate format: %s", bitrate)
	}
	return v * mult, nil
}

func adjustBitrates(bitrate int, candidates []string) []string {
	var result []string
	for _, b := range candidates {
		if v, err := parseBitrate(b); err == nil && v <= bitrate {
			result = append(result, b)
		}
	}
	if len(result) == 0 {
		return candidates[:1]
	}
	return result
}
