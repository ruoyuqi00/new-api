package claude

import (
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

var claudeTimeoutModelTag = regexp.MustCompile(`^[ \t\r\n]*\[req_[A-Za-z0-9_-]+\][ \t]+(\[(?:deepseek-v4\.1-flash|(?i:kiro[^\]\r\n]*))\])[ \t]*\r?\nRequest exceeded [0-9]+(?:\.[0-9]+)?s limit(?:\r?\n|$)`)

func claudeTimeoutModelTagRange(text string, complete bool) (int, int) {
	match := claudeTimeoutModelTag.FindStringSubmatchIndex(text)
	if match == nil || (!complete && text[match[1]-1] != '\n') {
		return -1, -1
	}
	return match[2], match[3]
}

func claudeStreamTextPath(data string) string {
	switch gjson.Get(data, "type").String() {
	case "content_block_start":
		if gjson.Get(data, "content_block.type").String() == "text" {
			return "content_block.text"
		}
	case "content_block_delta":
		if gjson.Get(data, "delta.type").String() == "text_delta" {
			return "delta.text"
		}
	}
	return ""
}

// A provider can return its timeout notice as assistant text, split across SSE
// events. Hold only a possible notice prefix until its timeout header is known.
type claudeTimeoutTagFilter struct {
	pending []string
	prefix  strings.Builder
	decided bool
	removed bool
}

func (f *claudeTimeoutTagFilter) Filter(data string) ([]string, error) {
	if f.decided {
		return []string{data}, nil
	}

	path := claudeStreamTextPath(data)
	if path == "" {
		if len(f.pending) == 0 {
			return []string{data}, nil
		}
		f.pending = append(f.pending, data)
		switch gjson.Get(data, "type").String() {
		case "content_block_stop", "message_delta", "message_stop", "error":
			return f.Flush(true)
		}
		return nil, nil
	}

	text := gjson.Get(data, path).String()
	if text == "" && len(f.pending) == 0 {
		return []string{data}, nil
	}
	f.pending = append(f.pending, data)
	f.prefix.WriteString(text)
	prefix := f.prefix.String()
	if start, _ := claudeTimeoutModelTagRange(prefix, false); start >= 0 {
		return f.Flush(false)
	}

	trimmed := strings.TrimLeft(prefix, " \t\r\n")
	if len(prefix) > 512 || (!strings.HasPrefix("[req_", trimmed) && !strings.HasPrefix(trimmed, "[req_")) {
		return f.Flush(false)
	}
	return nil, nil
}

func (f *claudeTimeoutTagFilter) Flush(complete bool) ([]string, error) {
	if len(f.pending) == 0 {
		return nil, nil
	}
	events := f.pending
	f.pending = nil
	f.decided = true
	start, end := claudeTimeoutModelTagRange(f.prefix.String(), complete)
	if start < 0 {
		return events, nil
	}
	// Delete only the tag's bytes in each original event. Moving text between
	// block starts and deltas would change fallback usage accounting.
	offset := 0
	for i, event := range events {
		path := claudeStreamTextPath(event)
		if path == "" {
			continue
		}
		text := gjson.Get(event, path).String()
		localStart := max(0, start-offset)
		localEnd := min(len(text), end-offset)
		offset += len(text)
		if localStart >= localEnd {
			continue
		}
		var err error
		events[i], err = sjson.Set(event, path, text[:localStart]+text[localEnd:])
		if err != nil {
			return nil, err
		}
	}
	f.removed = true
	return events, nil
}
