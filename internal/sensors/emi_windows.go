//go:build windows

package sensors

import (
	"encoding/binary"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// emi.h 中定义的 GUID_DEVICE_ENERGY_METER 与 EMI IOCTL 控制码。
var guidDeviceEnergyMeter = windows.GUID{
	Data1: 0x45BD8344, Data2: 0x7ED6, Data3: 0x49CF,
	Data4: [8]byte{0xA4, 0x40, 0xC2, 0x76, 0xC9, 0x33, 0xB0, 0x53},
}

const (
	ioctlEMIGetVersion      = 0x00224000
	ioctlEMIGetMetadataSize = 0x00224004
	ioctlEMIGetMetadata     = 0x00224008
	ioctlEMIGetMeasurement  = 0x0022400C
	// emiMetadataMinimum 是可解析的最小元数据长度。
	emiMetadataMinimum = 68
	// emiMeasurementSize 为单条 EMI_CHANNEL_MEASUREMENT_DATA 长度：
	// AbsoluteEnergy（8 字节，皮瓦时）、AbsoluteTime（8 字节，100 纳秒）。
	emiMeasurementSize = 16
)

var (
	modSetupAPI                          = windows.NewLazySystemDLL("setupapi.dll")
	procSetupDiEnumDeviceInterfaces      = modSetupAPI.NewProc("SetupDiEnumDeviceInterfaces")
	procSetupDiGetDeviceInterfaceDetailW = modSetupAPI.NewProc("SetupDiGetDeviceInterfaceDetailW")
)

// spDeviceInterfaceData 对应 Windows API 的 SP_DEVICE_INTERFACE_DATA 结构。
type spDeviceInterfaceData struct {
	size      uint32
	classGUID windows.GUID
	flags     uint32
	reserved  uintptr
}

// nativeEMI 通过 SetupAPI 与 DeviceIoControl 访问 Windows 能量计接口（EMI）。
type nativeEMI struct{}

// paths 枚举当前在用的全部能量计设备路径。
// Windows 为每个电表创建一个设备接口，封装功率通道不一定位于首个设备。
func (nativeEMI) paths() ([]string, error) {
	set, err := windows.SetupDiGetClassDevsEx(&guidDeviceEnergyMeter, "", 0,
		windows.DIGCF_PRESENT|windows.DIGCF_DEVICEINTERFACE, 0, "")
	if err != nil {
		return nil, nil
	}
	defer func() { _ = set.Close() }()

	var paths []string
	for index := uint32(0); ; index++ {
		data := spDeviceInterfaceData{size: uint32(unsafe.Sizeof(spDeviceInterfaceData{}))}
		r, _, e := procSetupDiEnumDeviceInterfaces.Call(uintptr(set), 0,
			uintptr(unsafe.Pointer(&guidDeviceEnergyMeter)), uintptr(index), uintptr(unsafe.Pointer(&data)))
		if r == 0 {
			if errors.Is(e, windows.ERROR_NO_MORE_ITEMS) {
				return paths, nil
			}
			return nil, fmt.Errorf("SetupDiEnumDeviceInterfaces 失败: %d", errnoValue(e))
		}
		if path, ok := interfacePath(set, &data); ok {
			paths = append(paths, path)
		}
	}
}

func errnoValue(err error) uint32 {
	var errno windows.Errno
	if errors.As(err, &errno) {
		return uint32(errno)
	}
	return 0
}

// interfacePath 解析 SP_DEVICE_INTERFACE_DETAIL_DATA_W：
// 起始为固定头大小 cbSize（64 位下为 8，32 位下为 6），其后为以 NUL 结尾的设备路径。
func interfacePath(set windows.DevInfo, data *spDeviceInterfaceData) (string, bool) {
	var required uint32
	_, _, _ = procSetupDiGetDeviceInterfaceDetailW.Call(uintptr(set), uintptr(unsafe.Pointer(data)),
		0, 0, uintptr(unsafe.Pointer(&required)), 0)
	if required <= 4 {
		return "", false
	}
	buffer := make([]uint64, (required+7)/8)
	cbSize := uint32(6)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		cbSize = 8
	}
	*(*uint32)(unsafe.Pointer(&buffer[0])) = cbSize
	r, _, _ := procSetupDiGetDeviceInterfaceDetailW.Call(uintptr(set), uintptr(unsafe.Pointer(data)),
		uintptr(unsafe.Pointer(&buffer[0])), uintptr(required), uintptr(unsafe.Pointer(&required)), 0)
	if r == 0 {
		return "", false
	}
	path := unsafe.Slice((*uint16)(unsafe.Add(unsafe.Pointer(&buffer[0]), 4)), (required-4)/2)
	return windows.UTF16ToString(path), true
}

func openEMI(path string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
}

// channels 读取设备包含的通道名列表；无法打开设备时返回 nil。
func (nativeEMI) channels(path string) ([]string, error) {
	h, err := openEMI(path)
	if err != nil {
		return nil, nil
	}
	defer func() { _ = windows.CloseHandle(h) }()
	return readSupportedChannels(
		func() (uint16, error) { return emiVersion(h) },
		func(version uint16) ([]string, error) { return emiChannelNames(h, version) })
}

func emiVersion(h windows.Handle) (uint16, error) {
	var buffer [2]byte
	if err := ioctl(h, ioctlEMIGetVersion, buffer[:]); err != nil {
		return 0, errors.New("IOCTL_EMI_GET_VERSION 失败")
	}
	return binary.LittleEndian.Uint16(buffer[:]), nil
}

func emiChannelNames(h windows.Handle, version uint16) ([]string, error) {
	var sizeBuffer [4]byte
	if err := ioctl(h, ioctlEMIGetMetadataSize, sizeBuffer[:]); err != nil {
		return nil, errors.New("IOCTL_EMI_GET_METADATA_SIZE 失败")
	}
	size := int32(binary.LittleEndian.Uint32(sizeBuffer[:]))
	if size <= emiMetadataMinimum {
		return nil, errors.New("EMI 元数据过短")
	}
	metadata := make([]byte, size)
	if err := ioctl(h, ioctlEMIGetMetadata, metadata); err != nil {
		return nil, errors.New("IOCTL_EMI_GET_METADATA 失败")
	}
	return parseChannelNames(version, metadata)
}

// measure 读取指定通道的累计能量与时间戳。
func (nativeEMI) measure(path string, channelCount, index int) (energy, at uint64, err error) {
	h, err := openEMI(path)
	if err != nil {
		return 0, 0, errEMIOpen
	}
	defer func() { _ = windows.CloseHandle(h) }()
	buffer := make([]byte, channelCount*emiMeasurementSize)
	if err := ioctl(h, ioctlEMIGetMeasurement, buffer); err != nil {
		return 0, 0, errors.New("IOCTL_EMI_GET_MEASUREMENT 失败")
	}
	offset := index * emiMeasurementSize
	return binary.LittleEndian.Uint64(buffer[offset:]), binary.LittleEndian.Uint64(buffer[offset+8:]), nil
}

func ioctl(h windows.Handle, code uint32, out []byte) error {
	var returned uint32
	return windows.DeviceIoControl(h, code, nil, 0, &out[0], uint32(len(out)), &returned, nil)
}
