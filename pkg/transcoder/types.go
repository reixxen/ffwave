package transcoder

type Codec byte
type Format byte
type Ext byte

const (
	CodecAAC Codec = iota
	CodecVorbis
	CodecOpus
)

const (
	FormatHLS Format = iota
	FormatOGG
)

const (
	ExtM3U8 Ext = iota
	ExtOGG
)

func (c Codec) String() string {
	switch c {
	case CodecAAC:
		return "aac"
	case CodecVorbis:
		return "libvorbis"
	case CodecOpus:
		return "libopus"
	default:
		return "unknown"
	}
}

func (f Format) String() string {
	switch f {
	case FormatHLS:
		return "hls"
	case FormatOGG:
		return "ogg"
	default:
		return "unknown"
	}
}

func (e Ext) String() string {
	switch e {
	case ExtM3U8:
		return "m3u8"
	case ExtOGG:
		return "ogg"
	default:
		return "unknown"
	}
}
