package vault

import (
	"bytes"
	"os"
)

// NewFileJournal 创建基于文件的 Journal，每行一条 JSON 记录。
func NewFileJournal(path string) Journal {
	return &fileJournal{path: path}
}

type fileJournal struct {
	path string
}

func (j *fileJournal) Append(records []string) error {
	f, err := os.OpenFile(j.path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := j.discardIncompleteTail(f); err != nil {
		return err
	}
	for _, rec := range records {
		if _, err := f.WriteString(rec + "\n"); err != nil {
			return err
		}
	}
	return f.Sync()
}

func (j *fileJournal) discardIncompleteTail(f *os.File) error {
	stat, err := f.Stat()
	if err != nil || stat.Size() == 0 {
		return err
	}
	var last [1]byte
	if _, err := f.ReadAt(last[:], stat.Size()-1); err != nil {
		return err
	}
	if last[0] == '\n' {
		return nil
	}
	// 重启后从最后一条完整记录继续写，避免新记录拼到半条记录上。
	data, err := os.ReadFile(j.path)
	if err != nil {
		return err
	}
	return os.Truncate(j.path, int64(bytes.LastIndexByte(data, '\n')+1))
}

func (j *fileJournal) Scan() ([]string, error) {
	data, err := os.ReadFile(j.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	// 读取以换行结束的完整记录，跳过中断写入留下的尾部片段。
	lines := splitLines(string(data))
	return lines, nil
}

// splitLines 按 '\n' 切分字符串，跳过末尾空行。
func splitLines(s string) []string {
	var result []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			if i > start {
				result = append(result, s[start:i])
			}
			start = i + 1
		}
	}
	return result
}
