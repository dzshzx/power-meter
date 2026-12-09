# 笔记本功率监测术语

本文定义描述笔记本供电链路时的电气边界、决定计算公式的供电状态，以及标明数值可信程度的测量类别。不同传感器测量的环节不同，提及任一数值时都必须明确其边界。

## 语言

### 功率边界

**整机输入功率(System Input Power)**:
经由电脑外部电源输入口进入整机的瞬时电功率，等于系统负载功率、带符号的电池端净功率与机内转换损耗之和。机内没有传感器能直接测量该边界，因此本应用只展示下文的估算值。
_避免_: Charger Power、Charging Port Power

**电池端净功率(Net Battery Terminal Power)**:
流经电池包端子的带符号电功率。正值表示电流流入电池（充电），负值表示电流从电池流向系统（放电）。
_避免_: Battery Absorbed Power、Charging Power

**电池充电功率(Battery Charge Power)**:
电池充电时电池端子的非负功率。若同一指标需要同时表示充放电，应使用电池端净功率。
_避免_: Stored Chemical Power

**电池端放电功率(Battery Discharge Power)**:
电池放电时电池端净功率的非负绝对值。纯电池供电时，它是系统负载功率的实测来源；接外部电源时，它表示电池对系统的补充功率。
_避免_: Battery Drain、Negative Charging Power

**CPU 包功率(CPU Package Power)**:
处理器封装消耗的功率，直接从主板能量计接口（EMI）供电轨读取，无需驱动或管理员权限。它是系统负载功率的组成部分，也用于交叉校验平台功率计数器的能量单位。
_避免_: CPU Power、Processor Power Draw、Platform Power

**系统负载功率(System Load Power)**:
电脑内部各组件在运行中消耗的总功率，不含流入电池的功率。纯电池供电时可直接实测，因为机器消耗的每一瓦都从电池端子流出；接外部电源时只能估算。
_避免_: Motherboard Power、Whole-machine Power Draw

**平台功率(Platform Power)**:
处理器平台级能量计数器（Intel Psys，`MSR_PLATFORM_ENERGY_STATUS`）上报的功率，涵盖处理器封装及主板接入该计数器的平台供电轨，不含电池充电功率。具体涵盖哪些供电轨取决于整机厂的主板设计，因此它接近系统负载功率，但不能证明覆盖全部内部负载。展示时必须使用其本名，不能顶替相邻概念。
_避免_: System Input Power、System Load Power、CPU Power

**估算整机输入功率(Estimated System Input Power)**:
接外部电源时按「平台功率 + 带符号的电池端净功率」算出的整机输入功率。电池充电时累加，电池补充供电时扣除。由于现有计数器无法测出充电路径与内部转换损耗，该结果偏低。展示时必须保留估算标识，绝不能标成整机输入功率。
_避免_: System Input Power、Measured Input Power

**墙端输入功率(Wall Input Power)**:
外置电源适配器从交流市电插座获取的功率。它额外包含适配器自身的转换损耗，与整机输入功率不同。
_避免_: System Input Power、市电侧输入功率

### 供电状态

**供电状态(Supply State)**:
电池驱动对「当前电力来源」的判定，根据外接电源在线、充电、放电标志唯一归类为八种状态之一（`BatterySupplyState`）。界面选用哪个公式与说明文案取决于该状态，而不是原始标志位。
_避免_: charging flag、AC status、battery mode

| 状态                             | 含义                                             | 整机功率行展示                                           |
| -------------------------------- | ------------------------------------------------ | -------------------------------------------------------- |
| External Power Idle              | 外接电源在线，电池既不充电也不放电               | 估算整机输入功率 = 平台功率 + 0                          |
| External Power Charging          | 外接电源在线，电池充电中（端子功率为正）         | 估算整机输入功率 = 平台功率 + 电池充电功率               |
| External Power Supplemented      | 外接电源在线，电池同时向系统供电（端子功率为负） | 估算整机输入功率 = 平台功率 − 电池补充功率；绝不截断为零 |
| External Power Direction Unknown | 外接电源在线，固件未上报电池充放电方向           | 估算整机输入功率（电池项不可用）                         |
| Battery Discharging              | 未接外接电源，电池放电中                         | 系统负载功率 = 电池端放电功率（实测）                    |
| Battery Direction Unknown        | 未接外接电源，固件未上报充放电速率               | 系统负载功率不可用，并附原因                             |
| Unavailable                      | 完全无法获取电池状态                             | 不可用，并附原因                                         |
| Inconsistent                     | 标志位矛盾（同时充电和放电，或未插电却显示充电） | 不可用，并附原因；绝不猜测                               |

界面为每种状态展示本地化文案（`BatterySupplyStates`）；切换界面语言不会改变供电状态、功率边界、测量类别、正负号约定或统计时间窗口。

**电池补充(Battery Supplementation)**:
即 External Power Supplemented 场景：适配器功率不足以覆盖整机负载，插电状态下电池仍需放电补充。其负的电池端净功率必须从估算值中扣除，绝不能截断为零。
_避免_: hybrid mode、fake charging

### 测量类别

**实测(Measured)**:
直接从硬件计数器或固件速率读出的、且边界与名称完全一致的数值（电池端子、CPU 包、平台功率、纯电池下的系统负载功率）。
_避免_: accurate、exact

**估算(Estimated)**:
由两个或多个实测值推导得出、且缺少现有计数器未能测出部分的数值（估算整机输入功率、估算电池电流）。估算值在界面上始终带有 `≈` 前缀并采用浅一档配色；绝不把估算值当成实测值展示，也绝不用相邻边界的数值顶替缺失项。
_避免_: 把近似值当实测展示、Contract

## 示例

开发：「插电时电池显示 −5 W，整机功率行要不要直接显示平台功率？」

领域专家：「不行。这属于电池补充（External Power Supplemented），估算值应为平台功率 + (−5 W)，标注为估算整机输入功率并带 `≈`。丢掉负项会高估整机输入功率。」
