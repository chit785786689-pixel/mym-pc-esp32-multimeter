//go:build !windows

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
)

func listSerialPorts() []SerialPortInfo {
	patterns := []string{"/dev/ttyACM*", "/dev/ttyUSB*"}
	if runtime.GOOS == "darwin" {
		patterns = []string{"/dev/cu.usbmodem*", "/dev/cu.usbserial*"}
	}
	var ports []SerialPortInfo
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		for _, m := range matches {
			ports = append(ports, SerialPortInfo{
				Port:        m,
				Description: "USB Serial Device",
			})
		}
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].Port < ports[j].Port })
	return ports
}

func openSerialPort(portName string, baud int) (io.ReadWriteCloser, error) {
	if portName == "" {
		return nil, fmt.Errorf("empty serial port")
	}
	// Configure raw mode with stty
	flag := "-F"
	if runtime.GOOS == "darwin" {
		flag = "-f"
	}
	_ = exec.Command("stty", flag, portName, strconv.Itoa(baud), "cs8", "-cstopb", "-parenb", "raw", "-echo", "min", "0", "time", "1").Run()

	f, err := os.OpenFile(portName, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s: %w", portName, err)
	}
	return f, nil
}
