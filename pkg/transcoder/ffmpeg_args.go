package transcoder

type FfmpegArgs struct {
	argsMap   map[string]string
	orderKeys []string
	output    string
}

func newFfmpegArgs() *FfmpegArgs {
	return &FfmpegArgs{
		argsMap:   make(map[string]string),
		orderKeys: []string{},
	}
}

func (f *FfmpegArgs) set(key, value string) {
	if _, exists := f.argsMap[key]; !exists {
		f.orderKeys = append(f.orderKeys, key)
	}
	f.argsMap[key] = value
}

func (f *FfmpegArgs) setFlag(flag string) {
	f.set(flag, "")
}

func (f *FfmpegArgs) setOutput(output string) {
	f.output = output
}

func (f *FfmpegArgs) toSlice() []string {
	var args []string
	for _, key := range f.orderKeys {
		val := f.argsMap[key]
		args = append(args, key)
		if val != "" {
			args = append(args, val)
		}
	}
	if f.output != "" {
		args = append(args, f.output)
	}
	return args
}
