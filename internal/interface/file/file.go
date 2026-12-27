package file

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func WriteFile(path, data string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".writing-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func ReadJson[T any](path, prefix string) ([]T, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	body, ok := bytes.CutPrefix(data, []byte(prefix))
	if !ok {
		return nil, errors.New("invalid data prefix")
	}
	var result []T
	err = json.Unmarshal(body, &result)
	return result, err
}

func WriteJson[T any](path, prefix string, content T) error {
	var buffer bytes.Buffer
	enc := json.NewEncoder(&buffer)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(content); err != nil {
		return err
	}
	return WriteFile(path, prefix+buffer.String())
}
