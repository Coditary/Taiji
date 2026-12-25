package events

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strings"
)

// ReadFile loads all events from a JSONL file (oldest first) without a fixed 64 KB line limit.
func ReadFile(path string) ([]Event, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []Event
	reader := bufio.NewReaderSize(f, 64*1024)
	for {
		line, readErr := reader.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			var ev Event
			if err := json.Unmarshal([]byte(trimmed), &ev); err == nil {
				out = append(out, ev)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return out, readErr
		}
	}
	return out, nil
}
