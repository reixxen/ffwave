package transcoder

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

type ProbeResult struct {
	Streams []struct {
		Index         int               `json:"index"`
		CodecName     string            `json:"codec_name"`
		CodecLongName string            `json:"codec_long_name"`
		CodecType     string            `json:"codec_type"`
		SampleRate    string            `json:"sample_rate"`
		Channels      int               `json:"channels"`
		BitRate       string            `json:"bit_rate"`
		Duration      string            `json:"duration"`
		Tags          map[string]string `json:"tags,omitempty"`
	} `json:"streams"`
	Format struct {
		Filename   string            `json:"filename"`
		FormatName string            `json:"format_name"`
		Duration   string            `json:"duration"`
		Size       string            `json:"size"`
		BitRate    string            `json:"bit_rate"`
		Tags       map[string]string `json:"tags,omitempty"`
	} `json:"format"`
}

func (p *ProbeResult) unmarshal(data []byte) error {
	if err := json.Unmarshal(data, p); err != nil {
		return fmt.Errorf("failed to parse ffprobe output: %w", err)
	}
	return nil
}

func (p *ProbeResult) getBitrate() int {
	for _, stream := range p.Streams {
		if stream.CodecType == "audio" && stream.BitRate != "" && stream.BitRate != "0" {
			if bitrate, err := strconv.Atoi(stream.BitRate); err == nil {
				return bitrate
			}
		}
	}

	if p.Format.BitRate != "" && p.Format.BitRate != "0" {
		if bitrate, err := strconv.Atoi(p.Format.BitRate); err == nil {
			return bitrate
		}
	}
	return 0
}

func (p *ProbeResult) getChannels() int {
	for _, s := range p.Streams {
		if s.CodecType == "audio" && s.Channels > 0 {
			return s.Channels
		}
	}
	return 2
}

func parseBitrate(str string) (int, error) {
	if len(str) == 0 {
		return 0, errors.New("empty bitrate")
	}

	unit := str[len(str)-1]
	mult := 1
	num := str

	switch unit {
	case 'k', 'K':
		mult = 1000
		num = str[:len(str)-1]
	case 'M', 'm':
		mult = 1000000
		num = str[:len(str)-1]
	default:
		if unit < '0' || unit > '9' {
			return 0, fmt.Errorf("invalid bitrate format: %q", str)
		}
	}

	v, err := strconv.Atoi(num)
	if err != nil {
		return 0, fmt.Errorf("invalid bitrate: %q", str)
	}
	return v * mult, nil
}
