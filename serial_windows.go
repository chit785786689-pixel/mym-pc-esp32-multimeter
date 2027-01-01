//go:build windows

package main

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modKernel32             = syscall.NewLazyDLL("kernel32.dll")
	procGetCommState        = modKernel32.NewProc("GetCommState")
	procSetCommState        = modKernel32.NewProc("SetCommState")
	procSetCommTimeouts     = modKernel32.NewProc("SetCommTimeouts")
	procSetupComm           = modKernel32.NewProc("SetupComm")
	procPurgeComm           = modKernel32.NewProc("PurgeComm")
	procEscapeCommFunction  = modKernel32.NewProc("EscapeCommFunction")

	modAdvapi32       = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegEnumValueW = modAdvapi32.NewProc("RegEnumValueW")
	procRegCloseKey   = modAdvapi32.NewProc("RegCloseKey")
)

const (
	hkeyLocalMachine = uintptr(0x80000002)
	keyRead          = uintptr(0x20019)
	errorNoMoreItems = 259

	escapeSetRTS = 3
	escapeSetDTR = 5

	purgeTxAbort = 0x0001
	purgeRxAbort = 0x0002
	purgeTxClear = 0x0004
	purgeRxClear = 0x0008
)

type winDCB struct {
	DCBlength  uint32
	BaudRate   uint32
	Flags      uint32
	WReserved  uint16
	XonLim     uint16
	XoffLim    uint16
	ByteSize   byte
	Parity     byte
	StopBits   byte
	XonChar    byte
	XoffChar   byte
	ErrorChar  byte
	EofChar    byte
	EvtChar    byte
	WReserved1 uint16
}

type winCommTimeouts struct {
	ReadIntervalTimeout         uint32
	ReadTotalTimeoutMultiplier  uint32
	ReadTotalTimeoutConstant    uint32
	WriteTotalTimeoutMultiplier uint32
	WriteTotalTimeoutConstant   uint32
}

type winSerialPort struct {
	handle syscall.Handle
}

func (p *winSerialPort) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	var done uint32
	err := syscall.ReadFile(p.handle, b, &done, nil)
	if err != nil {
		return int(done), err
	}
	return int(done), nil
}

func (p *winSerialPort) Write(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	var done uint32
	err := syscall.WriteFile(p.handle, b, &done, nil)
	if err != nil {
		return int(done), err
	}
	return int(done), nil
}

func (p *winSerialPort) Close() error {
	if p.handle == 0 || p.handle == syscall.InvalidHandle {
		return nil
	}
	h := p.handle
	p.handle = syscall.InvalidHandle
	return syscall.CloseHandle(h)
}

func openSerialPort(portName string, baud int) (io.ReadWriteCloser, error) {
	clean := strings.TrimSpace(portName)
	if clean == "" {
		return nil, fmt.Errorf("empty COM port name")
	}
	fullPath := clean
	if !strings.HasPrefix(fullPath, `\\.\`) {
		fullPath = `\\.\` + fullPath
	}

	pathPtr, err := syscall.UTF16PtrFromString(fullPath)
	if err != nil {
		return nil, err
	}

	h, err := syscall.CreateFile(
		pathPtr,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s: %w", clean, err)
	}

	// Set RX/TX buffers
	_, _, _ = procSetupComm.Call(uintptr(h), 4096, 4096)

	var dcb winDCB
	dcb.DCBlength = uint32(unsafe.Sizeof(dcb))
	r, _, err := procGetCommState.Call(uintptr(h), uintptr(unsafe.Pointer(&dcb)))
	if r == 0 {
		_ = syscall.CloseHandle(h)
		return nil, fmt.Errorf("GetCommState failed: %w", err)
	}

	dcb.BaudRate = uint32(baud)
	dcb.ByteSize = 8
	dcb.Parity = 0   // NOPARITY
	dcb.StopBits = 0 // ONESTOPBIT
	// fBinary (1<<0) | DTR_CONTROL_ENABLE (1<<4) | RTS_CONTROL_ENABLE (1<<12)
	// Both DTR=1 & RTS=1 keeps ESP32 auto-reset EN=HIGH, IO0=HIGH and enables ESP32-S3 native USB CDC TX.
	dcb.Flags = (1 << 0) | (1 << 4) | (1 << 12)

	r, _, err = procSetCommState.Call(uintptr(h), uintptr(unsafe.Pointer(&dcb)))
	if r == 0 {
		_ = syscall.CloseHandle(h)
		return nil, fmt.Errorf("SetCommState failed: %w", err)
	}

	timeouts := winCommTimeouts{
		ReadIntervalTimeout:         20,
		ReadTotalTimeoutMultiplier:  0,
		ReadTotalTimeoutConstant:    120,
		WriteTotalTimeoutMultiplier: 0,
		WriteTotalTimeoutConstant:   500,
	}
	r, _, err = procSetCommTimeouts.Call(uintptr(h), uintptr(unsafe.Pointer(&timeouts)))
	if r == 0 {
		_ = syscall.CloseHandle(h)
		return nil, fmt.Errorf("SetCommTimeouts failed: %w", err)
	}

	_, _, _ = procEscapeCommFunction.Call(uintptr(h), escapeSetDTR)
	_, _, _ = procEscapeCommFunction.Call(uintptr(h), escapeSetRTS)
	_, _, _ = procPurgeComm.Call(uintptr(h), purgeRxClear|purgeTxClear|purgeRxAbort|purgeTxAbort)

	return &winSerialPort{handle: h}, nil
}

func friendlyDeviceLabel(devPath string) string {
	upper := strings.ToUpper(devPath)
	switch {
	case strings.Contains(upper, "USBSER"):
		return "USB Serial / ESP32-S3 Native USB"
	case strings.Contains(upper, "SILABSER"):
		return "CP210x USB-UART Bridge"
	case strings.Contains(upper, "VCP"), strings.Contains(upper, "CH34"):
		return "CH340/VCP USB-UART"
	case strings.Contains(upper, "BTH"):
		return "Bluetooth Serial"
	default:
		return devPath
	}
}

func comPortSortKey(port string) int {
	upper := strings.ToUpper(port)
	if strings.HasPrefix(upper, "COM") {
		if n, err := strconv.Atoi(strings.TrimPrefix(upper, "COM")); err == nil {
			return n
		}
	}
	return 9999
}

func listSerialPorts() []SerialPortInfo {
	subKey, err := syscall.UTF16PtrFromString(`HARDWARE\DEVICEMAP\SERIALCOMM`)
	if err != nil {
		return nil
	}

	var hKey uintptr
	ret, _, _ := procRegOpenKeyExW.Call(
		hkeyLocalMachine,
		uintptr(unsafe.Pointer(subKey)),
		0,
		keyRead,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if ret != 0 {
		return nil
	}
	defer procRegCloseKey.Call(hKey)

	var ports []SerialPortInfo
	for idx := uint32(0); idx < 256; idx++ {
		nameBuf := make([]uint16, 256)
		nameLen := uint32(len(nameBuf))
		dataBuf := make([]uint16, 256)
		dataBytes := uint32(len(dataBuf) * 2)
		var valType uint32

		r, _, _ := procRegEnumValueW.Call(
			hKey,
			uintptr(idx),
			uintptr(unsafe.Pointer(&nameBuf[0])),
			uintptr(unsafe.Pointer(&nameLen)),
			0,
			uintptr(unsafe.Pointer(&valType)),
			uintptr(unsafe.Pointer(&dataBuf[0])),
			uintptr(unsafe.Pointer(&dataBytes)),
		)
		if r == errorNoMoreItems {
			break
		}
		if r != 0 {
			continue
		}

		devName := syscall.UTF16ToString(nameBuf[:nameLen])
		portName := strings.TrimSpace(syscall.UTF16ToString(dataBuf))
		if portName == "" {
			continue
		}
		ports = append(ports, SerialPortInfo{
			Port:        portName,
			Description: friendlyDeviceLabel(devName),
		})
	}

	sort.Slice(ports, func(i, j int) bool {
		ki, kj := comPortSortKey(ports[i].Port), comPortSortKey(ports[j].Port)
		if ki != kj {
			return ki < kj
		}
		return ports[i].Port < ports[j].Port
	})
	return ports
}
