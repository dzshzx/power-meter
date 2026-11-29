//go:build windows

package sensors

import (
	"errors"
	"runtime"
	"sync"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"

	"github.com/dzshzx/power-meter/internal/power"
)

// CoInitializeEx 在线程已加入 COM 套间时返回的状态码：同模型套间仍须配对反初始化，不同模型套间则直接沿用现有套间。
const (
	sFalse           = 1
	rpcEChangedMode  = 0x80010106
	batteryNamespace = `root\WMI`
	batteryQuery     = "SELECT * FROM BatteryStatus"
)

// readBattery 查询所有在用的 BatteryStatus 实例，并与系统电量百分比合并。
func readBattery() (*power.BatteryReading, error) {
	packs, err := queryBatteryStatus()
	if err != nil {
		return nil, err
	}
	return batteryReading(packs, systemPercentage()), nil
}

// keepMTA 在进程生命周期内持续持有进程级多线程套间（MTA）。主线程采用单线程套间，
// 窗口隐藏时若无其他线程持有 MTA，每次轮询都会反复创建并销毁 MTA，在托盘每秒采集的场景下每次都会泄漏一个事件句柄。
var keepMTA = sync.OnceFunc(func() {
	var cookie uintptr
	_, _, _ = procCoIncrementMTAUsage.Call(uintptr(unsafe.Pointer(&cookie)))
})

var procCoIncrementMTAUsage = windows.NewLazySystemDLL("ole32.dll").NewProc("CoIncrementMTAUsage")

// queryBatteryStatus 在当前 goroutine 绑定的系统线程上执行 WMI 查询，加入线程既有套间或进程 MTA。
func queryBatteryStatus() ([]wmiBattery, error) {
	keepMTA()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err == nil {
		defer ole.CoUninitialize()
	} else {
		var oleErr *ole.OleError
		if !errors.As(err, &oleErr) {
			return nil, err
		}
		switch oleErr.Code() {
		case sFalse:
			defer ole.CoUninitialize()
		case rpcEChangedMode:
		default:
			return nil, err
		}
	}

	unknown, err := oleutil.CreateObject("WbemScripting.SWbemLocator")
	if err != nil {
		return nil, err
	}
	defer unknown.Release()
	locator, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return nil, err
	}
	defer locator.Release()
	serviceVariant, err := oleutil.CallMethod(locator, "ConnectServer", ".", batteryNamespace)
	if err != nil {
		return nil, err
	}
	defer func() { _ = serviceVariant.Clear() }()
	resultVariant, err := oleutil.CallMethod(serviceVariant.ToIDispatch(), "ExecQuery", batteryQuery)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resultVariant.Clear() }()

	var packs []wmiBattery
	err = oleutil.ForEach(resultVariant.ToIDispatch(), func(v *ole.VARIANT) error {
		defer func() { _ = v.Clear() }()
		if pack, active := batteryInstance(v.ToIDispatch()); active {
			packs = append(packs, pack)
		}
		return nil
	})
	return packs, err
}

// batteryInstance 读取单个 BatteryStatus 实例；仅当实例存在 Active 属性且值为 false 时返回 false。
func batteryInstance(item *ole.IDispatch) (pack wmiBattery, active bool) {
	if v, ok := property(item, "Active"); ok && !wmiBool(v) {
		return pack, false
	}
	value := func(name string) any { v, _ := property(item, name); return v }
	return wmiBattery{
		PowerOnline:   wmiBool(value("PowerOnline")),
		Charging:      wmiBool(value("Charging")),
		Discharging:   wmiBool(value("Discharging")),
		ChargeRate:    wmiUint32(value("ChargeRate")),
		DischargeRate: wmiUint32(value("DischargeRate")),
		Voltage:       wmiUint32(value("Voltage")),
	}, true
}

// property 读取 WMI 实例的属性值；若实例缺少该属性则返回 false。
func property(item *ole.IDispatch, name string) (any, bool) {
	v, err := oleutil.GetProperty(item, name)
	if err != nil {
		return nil, false
	}
	defer func() { _ = v.Clear() }()
	return v.Value(), true
}

var procGetSystemPowerStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

// systemPowerStatus 对应 Windows API 的 SYSTEM_POWER_STATUS 结构。
type systemPowerStatus struct {
	acLineStatus        byte
	batteryFlag         byte
	batteryLifePercent  byte
	systemStatusFlag    byte
	batteryLifeTime     uint32
	batteryFullLifeTime uint32
}

// systemPercentage 返回操作系统汇总的整机电量百分比（而非单块电池的百分比）；未知时返回 -1。
func systemPercentage() int {
	var s systemPowerStatus
	if r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return -1
	}
	if s.batteryLifePercent > 100 {
		return -1
	}
	return int(s.batteryLifePercent)
}
