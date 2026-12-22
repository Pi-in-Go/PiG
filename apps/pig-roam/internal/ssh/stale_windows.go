//go:build windows

package ssh

import (
	"bytes"
	"encoding/csv"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

func processCommand(pid int) (string, error) {
	cmd := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/FO", "CSV", "/NH")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	rec, err := csv.NewReader(strings.NewReader(strings.TrimSpace(out.String()))).Read()
	if err != nil || len(rec) < 2 {
		return "", errors.New("process not found")
	}
	if strings.TrimSpace(rec[1]) != strconv.Itoa(pid) {
		return "", errors.New("process not found")
	}
	return strings.TrimSpace(rec[0]), nil
}

func terminateProcess(pid int) error {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Kill()
}

func processAlive(pid int) bool {
	_, err := processCommand(pid)
	return err == nil
}
