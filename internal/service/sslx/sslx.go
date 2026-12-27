package sslx

import (
	"bing16Service/internal/interface/git"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/spf13/viper"
	"strings"
	"time"
)

const path = "src/components/sslx/sslx.js"
const prefix = "export const DATA = "

func Add(data, id string) error {
	item := map[string]string{
		"content": "&emsp;&emsp;" + strings.ReplaceAll(data, "\n", "<br/>&emsp;&emsp;") + "<br/>",
		"time":    time.Now().Format("2006-01-02 15:04"),
		"pic":     "",
	}
	return git.Publish(viper.GetString("project.workspace"), path, id, fmt.Sprintf("%x", sha256.Sum256([]byte(data))), func(src []byte) ([]byte, error) {
		// Preserve old entries byte-for-byte, including unknown fields and HTML.
		var groups []json.RawMessage
		body, ok := bytes.CutPrefix(src, []byte(prefix))
		if !ok || json.Unmarshal(body, &groups) != nil || len(groups) == 0 {
			return nil, errors.New("invalid sslx data")
		}
		group := groups[len(groups)-1]
		dec := json.NewDecoder(bytes.NewReader(group))
		if token, err := dec.Token(); err != nil || token != json.Delim('{') {
			return nil, errors.New("invalid sslx group")
		}
		end := -1
		var hasItems bool
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			var value json.RawMessage
			if err := dec.Decode(&value); err != nil {
				return nil, err
			}
			if key == "lists" && len(value) >= 2 && value[0] == '[' {
				end = bytes.LastIndex(src, group) + int(dec.InputOffset()) - 1
				hasItems = len(bytes.TrimSpace(value[1:len(value)-1])) > 0
			}
		}
		if end < 0 {
			return nil, errors.New("missing sslx list")
		}
		var out bytes.Buffer
		out.Write(bytes.TrimRight(src[:end], " \r\n\t"))
		if hasItems {
			out.WriteByte(',')
		}
		out.WriteString("\n      ")
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("      ", "  ")
		if err := enc.Encode(item); err != nil {
			return nil, err
		}
		out.WriteString("    ")
		out.Write(src[end:])
		return out.Bytes(), nil
	})
}
