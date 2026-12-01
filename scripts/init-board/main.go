package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed board.defaults.json
var defaultBoard []byte

func main() {
	home, err := os.UserHomeDir()
	if err == nil {
		err = initBoard(filepath.Join(home, ".argo", "agent.json"))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func initBoard(configPath string) error {
	path, err := filepath.EvalSymlinks(configPath)
	if err != nil {
		return fmt.Errorf("定位 %s 失败 (%w)", configPath, err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(original, &config); err != nil {
		return fmt.Errorf("解析 %s 失败 (%w)", configPath, err)
	}
	if config == nil {
		return fmt.Errorf("%s 的顶层应为 JSON 对象", configPath)
	}
	for key := range config {
		if strings.EqualFold(key, "board") {
			fmt.Printf("%s 已有 board，跳过初始化\n", configPath)
			return nil
		}
	}

	config["board"] = defaultBoard
	updated, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	if err := replaceConfig(path, original, append(updated, '\n')); err != nil {
		return fmt.Errorf("更新 %s 失败 (%w)", configPath, err)
	}
	fmt.Printf("已写入 %s 的 board\n", configPath)
	return nil
}

func replaceConfig(path string, original, updated []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".agent-board-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())

	_, writeErr := file.Write(updated)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Chmod(file.Name(), info.Mode().Perm()); err != nil {
		return err
	}

	latest, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(latest, original) {
		return fmt.Errorf("agent.json 在初始化期间被修改，请重新运行")
	}
	return os.Rename(file.Name(), path)
}
