package transcoder

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/reixxen/ffwave/pkg/log"
)

var DefaultBitrates = []string{"128k", "192k", "320k"}

type Transcoder struct {
	ffclient   *FFmpegClient
	format     Format
	codec      Codec
	maxWorkers int
	defaultBRs []string
}

func New(ffclient *FFmpegClient, format Format, codec Codec) *Transcoder {
	return &Transcoder{
		ffclient:   ffclient,
		format:     format,
		codec:      codec,
		maxWorkers: 2,
		defaultBRs: DefaultBitrates,
	}
}

type TranscodeResult struct {
	Bitrate string
	Output  string
	Err     error
}

type TranscodeSummary struct {
	Success []TranscodeResult
	Failed  []TranscodeResult
}

func (t *Transcoder) Transcode(ctx context.Context, inputFile, outputDir string) (*TranscodeSummary, error) {
	start := time.Now()
	fileName := filepath.Base(inputFile)
	baseName := strings.TrimSuffix(fileName, filepath.Ext(fileName))

	logger := log.LoggerFromContext(ctx).With(
		"file", fileName,
		"format", t.format.String(),
		"codec", t.codec.String(),
	)

	logger.Info("Starting transcode process")

	bitrates, err := t.determineBitrates(ctx, inputFile)
	if err != nil {
		return nil, fmt.Errorf("failed to determine target bitrates: %w", err)
	}

	logger.Info("Target bitrates determined",
		slog.String("bitrates", strings.Join(bitrates, ", ")),
		slog.Int("count", len(bitrates)),
	)

	if err := t.prepareOutputDirs(outputDir, bitrates); err != nil {
		return nil, fmt.Errorf("failed to prepare output dirs: %w", err)
	}

	resultsCh := make(chan TranscodeResult, len(bitrates))
	sem := make(chan struct{}, t.maxWorkers)
	var wg sync.WaitGroup

	for i, br := range bitrates {
		wg.Add(1)
		sem <- struct{}{}

		go func(bitrate string, index int) {
			select {
			case <-ctx.Done():
				resultsCh <- TranscodeResult{Bitrate: bitrate, Err: ctx.Err()}
				return
			default:
				// continue
			}
			defer wg.Done()
			defer func() { <-sem }()

			start := time.Now()
			l := logger.With(
				slog.String("bitrate", bitrate),
				slog.Int("job", index+1),
				slog.Int("total", len(bitrates)),
			)
			outputFile := t.makeOutputPath(outputDir, baseName, bitrate)

			l.Info("Starting transcode job")
			args := t.buildAudioArgs(inputFile, outputFile, bitrate, 2).toSlice()
			err := t.ffclient.Run(ctx, args)

			duration := time.Since(start)
			humanDuration := duration.Round(time.Millisecond).String()
			if err != nil {
				l.Error("Transcode job failed",
					slog.String("error", err.Error()),
					slog.String("duration", humanDuration),
				)
				_ = t.cleanupOutput(outputFile)
				resultsCh <- TranscodeResult{Bitrate: bitrate, Err: err}
				return
			}

			l.Info("Transcode job completed",
				slog.String("duration", humanDuration),
			)
			resultsCh <- TranscodeResult{Bitrate: bitrate, Output: outputFile}
		}(br, i)
	}

	wg.Wait()
	close(resultsCh)

	var summary TranscodeSummary
	for res := range resultsCh {
		if res.Err != nil {
			summary.Failed = append(summary.Failed, res)
			continue
		}
		summary.Success = append(summary.Success, res)
	}

	totalDuration := time.Since(start)
	logger.Info("Transcode process completed",
		slog.Int("successful", len(summary.Success)),
		slog.Int("failed", len(summary.Failed)),
		slog.String("total_duration", totalDuration.Round(time.Millisecond).String()),
	)

	if len(summary.Success) == 0 {
		return &summary, fmt.Errorf("all transcoding attempts failed")
	}

	if t.format == FormatHLS {
		if err := buildHLSMaster(outputDir, baseName, summary.Success); err != nil {
			logger.Error("Failed to build HLS master playlist",
				slog.String("error", err.Error()),
			)
		} else {
			logger.Info("HLS master playlist created successfully")
		}
	}

	return &summary, nil
}

func (t *Transcoder) determineBitrates(ctx context.Context, inputFile string) ([]string, error) {
	logger := log.LoggerFromContext(ctx)

	probeJSON, err := t.ffclient.RunProbe(ctx, inputFile)
	if err != nil {
		return nil, fmt.Errorf("probe execution failed: %w", err)
	}

	var probeResult ProbeResult
	if err := probeResult.unmarshal(probeJSON); err != nil {
		return nil, fmt.Errorf("probe parsing failed: %w", err)
	}

	sourceBitrate := probeResult.getBitrate()
	if sourceBitrate <= 0 {
		logger.Info("Using default bitrates (source bitrate not detected)",
			slog.String("bitrates", strings.Join(t.defaultBRs, ", ")),
		)
		return t.defaultBRs, nil
	}

	sourceKbps := sourceBitrate / 1000
	logger.Info("Source bitrate detected",
		slog.String("bitrate", fmt.Sprintf("%d kbps", sourceKbps)),
	)

	var filtered []string
	for _, br := range t.defaultBRs {
		if v, err := parseBitrate(br); err == nil && v <= sourceBitrate {
			filtered = append(filtered, br)
		}
	}

	if len(filtered) == 0 {
		customBR := fmt.Sprintf("%dk", sourceKbps)
		logger.Info("All default bitrates exceed source, using source bitrate",
			slog.String("bitrate", customBR),
		)
		return []string{customBR}, nil
	}

	logger.Info("Filtered bitrates based on source",
		slog.String("selected", strings.Join(filtered, ", ")),
	)

	return filtered, nil
}

func (t *Transcoder) prepareOutputDirs(dir string, bitrates []string) error {
	for _, br := range bitrates {
		path := filepath.Join(dir, br)
		if err := os.MkdirAll(path, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", path, err)
		}
	}
	return nil
}

func (t *Transcoder) makeOutputPath(outputDir, baseName, bitrate string) string {
	outputPath := filepath.Join(outputDir, bitrate)
	var ext Ext
	switch t.format {
	case FormatHLS:
		ext = ExtM3U8
	case FormatOGG:
		ext = ExtOGG
	default:
		ext = ExtOGG
	}
	return filepath.Join(outputPath, fmt.Sprintf("%s_%s.%s", baseName, bitrate, ext.String()))
}

func (t *Transcoder) buildAudioArgs(input, output, bitrate string, channels int) *FfmpegArgs {
	args := newFfmpegArgs()
	args.set("-i", input)
	args.set("-y", "")
	args.set("-c:a", t.codec.String())
	args.set("-b:a", bitrate)
	args.set("-ac", strconv.Itoa(channels))
	args.setFlag("-vn")

	switch t.format {
	case FormatHLS:
		segmentName := output[:len(output)-len(filepath.Ext(output))]
		args.set("-f", "hls")
		args.set("-hls_time", "10")
		args.set("-hls_list_size", "0")
		args.set("-hls_segment_filename", segmentName+"_%03d.ts")
	case FormatOGG:
		args.set("-f", "ogg")
	default:
		return nil
	}
	args.setOutput(output)
	return args
}

func (t *Transcoder) cleanupOutput(output string) error {
	if t.format == FormatHLS {
		os.Remove(output)
		os.Remove(filepath.Join(filepath.Dir(output), "*.ts"))
	}
	return os.Remove(output)
}

func buildHLSMaster(outputDir, baseName string, success []TranscodeResult) error {
	type pair struct {
		Bitrate string
		Value   int
	}
	var pairs []pair
	for _, res := range success {
		if val, err := parseBitrate(res.Bitrate); err == nil {
			pairs = append(pairs, pair{res.Bitrate, val})
		}
	}

	sort.Slice(pairs, func(i, j int) bool { return pairs[i].Value < pairs[j].Value })

	var sb strings.Builder
	sb.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-INDEPENDENT-SEGMENTS\n")

	for _, p := range pairs {
		sb.WriteString(fmt.Sprintf("#EXT-X-STREAM-INF:BANDWIDTH=%d,NAME=\"%dk\"\n", p.Value, p.Value/1000))
		rel := filepath.ToSlash(filepath.Join(p.Bitrate, fmt.Sprintf("%s_%s.%s", baseName, p.Bitrate, ExtM3U8.String())))
		sb.WriteString(rel + "\n")
	}

	masterPath := filepath.Join(outputDir, fmt.Sprintf("%s_master.m3u8", baseName))
	return os.WriteFile(masterPath, []byte(sb.String()), 0o644)
}
