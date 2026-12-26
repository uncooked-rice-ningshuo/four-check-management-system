package observability

import "io"

// AsyncLogSink bounds memory and drops observability records when the sink stalls.
// The owned writer must stay open for the lifetime of the process.
func AsyncLogSink(w io.Writer) io.Writer {
	s := &asyncLogSink{queue: make(chan []byte, 256)}
	go func() {
		for line := range s.queue {
			_, _ = w.Write(line)
		}
	}()
	return s
}

type asyncLogSink struct{ queue chan []byte }

func (s *asyncLogSink) Write(p []byte) (int, error) {
	line := append([]byte(nil), p...)
	select {
	case s.queue <- line:
	default:
	}
	return len(p), nil
}
