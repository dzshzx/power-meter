package sensors

import (
	"encoding/binary"
	"errors"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/dzshzx/power-meter/internal/meter"
	"github.com/dzshzx/power-meter/internal/power"
)

// EMI 不可用原因与错误：以中文为源文案，展示时按界面语言翻译。
const (
	reasonNoEMIDevice     = "本机没有 EMI 电表设备"
	reasonNoPackage       = "EMI 没有 CPU 包功率通道"
	reasonEMIUnreadable   = "EMI 设备不可读: "
	reasonNoChannels      = "EMI 设备未报告任何通道"
	reasonEMIInitFailed   = "EMI 初始化失败: "
	reasonEMIOpenFailed   = "无法打开 EMI 设备"
	reasonEMIReadFailed   = "EMI 读取失败: "
	reasonBaseline        = "正在建立基准"
	reasonEMICounterReset = "EMI 计数器已重置，正在重建基准"
)

var (
	errEMIOpen            = errors.New(reasonEMIOpenFailed)
	errMetadataVersion    = errors.New("不支持的 EMI 元数据版本")
	errChannelTooShort    = errors.New("EMI 通道元数据过短")
	errChannelOutOfBounds = errors.New("EMI 通道名越界")
)

const (
	packageChannelSuffix = "_PKG"
	// emi.h 元数据结构中的字段偏移量（详见 parseChannelNames）。
	metadataV1NameSize = 70
	metadataV2Header   = 68
	channelNameSize    = 4
)

// emiDevices 抽象传感器使用的能量计接口（EMI）：枚举 GUID_DEVICE_ENERGY_METER 设备路径、
// 读取设备通道名（无法打开或版本未知时返回 nil），以及读取单通道累计能量（皮瓦时）与时间戳（100 纳秒为单位）。
type emiDevices interface {
	paths() ([]string, error)
	channels(path string) ([]string, error)
	measure(path string, channelCount, index int) (energy, time uint64, err error)
}

// emiSensor 从首个包含封装功率通道的 EMI 设备读取 CPU 包功率。EMI 无需安装驱动，也无需管理员权限。
//
// EMI 上报的是单调递增的累计能量计数器而非瞬时功率，因此从第二次采样起才能得出功率。
// 采样窗口采用设备自身的时间戳计算，本进程被系统调度挂起不会导致窗口失真。
type emiSensor struct {
	devices      emiDevices
	reason       string
	path         string
	channels     []string
	packageIndex int
	// discovered 记录当前所用设备的通道列表；若所有设备均无封装通道，则记录已检查过的全部设备通道。
	discovered []string
	errors     []string
	counter    emiCounter
}

func newEMISensor(devices emiDevices) *emiSensor {
	s := &emiSensor{devices: devices, packageIndex: -1}
	paths, err := devices.paths()
	if err != nil {
		s.reason = reasonEMIInitFailed + err.Error()
		return s
	}
	if len(paths) == 0 {
		s.reason = reasonNoEMIDevice
		return s
	}
	d := selectPackageDevice(paths, devices.channels)
	s.discovered, s.errors = d.discovered, d.errors
	if d.path != "" {
		s.path, s.channels = d.path, d.selected
		s.packageIndex = indexOfPackageChannel(d.selected)
	}
	switch {
	case s.packageIndex >= 0:
	case len(s.discovered) > 0:
		s.reason = reasonNoPackage
	case len(s.errors) > 0:
		s.reason = reasonEMIUnreadable + s.errors[0]
	default:
		s.reason = reasonNoChannels
	}
	return s
}

// emiDiscovery 记录选定的封装功率设备（若有），以及枚举过程中发现的全部通道与错误。
type emiDiscovery struct {
	path       string
	selected   []string
	discovered []string
	errors     []string
}

// selectPackageDevice 按顺序遍历设备，直到找到包含封装通道的设备。
// 部分机器除了通用 RAPL 外还会暴露 OEM 电表设备，前面设备不可读时不得掩盖后续可用设备。
func selectPackageDevice(paths []string, channels func(string) ([]string, error)) emiDiscovery {
	var d emiDiscovery
	for _, path := range paths {
		names, err := channels(path)
		if err != nil {
			d.errors = append(d.errors, path+": "+err.Error())
			continue
		}
		d.discovered = append(d.discovered, names...)
		if indexOfPackageChannel(names) >= 0 {
			d.path, d.selected = path, names
			return d
		}
	}
	return d
}

// readSupportedChannels 读取受支持元数据版本（1 或 2）设备的通道名；其他版本直接返回空。
func readSupportedChannels(version func() (uint16, error), names func(uint16) ([]string, error)) ([]string, error) {
	v, err := version()
	if err != nil {
		return nil, err
	}
	if v != 1 && v != 2 {
		return nil, nil
	}
	return names(v)
}

func indexOfPackageChannel(names []string) int {
	for i, name := range names {
		n := len(name) - len(packageChannelSuffix)
		if n >= 0 && strings.EqualFold(name[n:], packageChannelSuffix) {
			return i
		}
	}
	return -1
}

// parseChannelNames 解析 emi.h 定义的两种元数据结构。
//
// EMI_METADATA_V1：MeasurementUnit（4 字节）、HardwareOEM（32）、
// HardwareModel（32）、HardwareRevision（2）、MeteredHardwareNameSize（2）、
// MeteredHardwareName（单通道）。
//
// EMI_METADATA_V2：HardwareOEM（32）、HardwareModel（32）、HardwareRevision（2）、
// ChannelCount（2），随后每个通道依次为 MeasurementUnit（4）、ChannelNameSize（2）、ChannelName。
func parseChannelNames(version uint16, metadata []byte) ([]string, error) {
	if version == 1 {
		name, _, err := channelName(metadata, metadataV1NameSize)
		if err != nil {
			return nil, err
		}
		return []string{name}, nil
	}
	if version != 2 || len(metadata) < metadataV2Header {
		return nil, errMetadataVersion
	}
	count := int(binary.LittleEndian.Uint16(metadata[metadataV2Header-2:]))
	names := make([]string, 0, count)
	offset := metadataV2Header
	for range count {
		name, next, err := channelName(metadata, offset+channelNameSize)
		if err != nil {
			return nil, err
		}
		names = append(names, name)
		offset = next
	}
	return names, nil
}

// channelName 从 sizeOffset 处读取 2 字节长度并解码 UTF-16 通道名，返回通道名及紧随其后的偏移量。
func channelName(metadata []byte, sizeOffset int) (string, int, error) {
	if sizeOffset < 0 || sizeOffset+2 > len(metadata) {
		return "", 0, errChannelTooShort
	}
	size := int(binary.LittleEndian.Uint16(metadata[sizeOffset:]))
	start := sizeOffset + 2
	if size < 2 || size%2 != 0 || start+size > len(metadata) {
		return "", 0, errChannelOutOfBounds
	}
	units := make([]uint16, size/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(metadata[start+2*i:])
	}
	return strings.TrimRight(string(utf16.Decode(units)), "\x00 "), start + size, nil
}

// available 返回传感器是否已找到可用的封装功率通道。
func (s *emiSensor) available() bool { return s.reason == "" }

// read 采集一次 CPU 包功率读数。
func (s *emiSensor) read() *power.Sample {
	if !s.available() {
		return power.Unsupported(power.CPUPackage, s.reason)
	}
	energy, at, err := s.devices.measure(s.path, len(s.channels), s.packageIndex)
	switch {
	case errors.Is(err, errEMIOpen):
		return power.Unsupported(power.CPUPackage, reasonEMIOpenFailed)
	case err != nil:
		return power.Unsupported(power.CPUPackage, reasonEMIReadFailed+err.Error())
	}
	return s.counter.advance(energy, at, "EMI "+s.channels[s.packageIndex])
}

// emiCounter 根据前后两次累计能量读数计算 CPU 包功率。
type emiCounter struct {
	energy, time uint64
	ok           bool
}

func (c *emiCounter) advance(energy, at uint64, source string) *power.Sample {
	if !c.ok {
		c.energy, c.time, c.ok = energy, at, true
		return power.Unsupported(power.CPUPackage, reasonBaseline)
	}
	oldEnergy, oldTime := c.energy, c.time
	c.energy, c.time = energy, at
	watts, window, ok := emiPower(oldEnergy, oldTime, energy, at)
	if !ok {
		return power.Unsupported(power.CPUPackage, reasonEMICounterReset)
	}
	return power.FromValue(power.CPUPackage, power.Measured, watts, source, window)
}

// emiPower 计算两次读数之间的平均功率。若计数器或时钟回退，或采样间隔超出统计容限，
// 则不出数，由调用方以新读数重新建立基准。
func emiPower(oldEnergy, oldTime, energy, at uint64) (float64, time.Duration, bool) {
	if energy < oldEnergy || at <= oldTime {
		return 0, 0, false
	}
	ticks := at - oldTime
	seconds := float64(ticks) / 1e7
	if seconds > meter.MaximumGap {
		return 0, 0, false
	}
	watts := float64(energy-oldEnergy) / 1e12 * 3600 / seconds
	return watts, time.Duration(ticks) * 100, true
}
