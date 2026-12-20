# IC-9700 Remote IO

用于通过 CI-V 控制 Icom IC-9700 和 IC-705 的紧凑型 Windows 工作台。

## IC-705 双机型兼容与连接方式

当前工程保留 IC-9700 原有串口与 SkyCAT ASCII 辅助协议，并增加 IC-705 专用配置：CI-V 地址 `A4`、DATA OFF MOD / DATA MOD、USB AF/IF 与 WLAN AF/IF 命令选择器。IC-705 的 USB 与 Bluetooth SPP 通过 Windows 虚拟 COM 端口连接。

### IC-705 Wi-Fi（RS-BA1）

Wi-Fi 连接使用 IC-705 内置 WLAN Remote Control 协议，网络部分为 RS-BA1 UDP 会话。设置弹窗需要填写电台 IP、WLAN Remote Settings 的用户名和密码，默认 UDP 端口为控制 `50001`、CI-V 串口数据 `50002`、音频 `50003`。使用 IC-705 自建接入点时默认地址为 `192.168.59.1`；使用路由器时请填写电台在局域网中获得的 IP。

连接前请在 IC-705 的 `SET > WLAN Set > Remote Settings` 中开启 `Network Control`，确认用户名、密码及 UDP 端口与应用配置一致。应用会建立控制、串口和 RS-BA1 音频会话以符合该协议的会话协商要求；音频数据只在网络层接收并丢弃，软件不启用音频播放或发送功能。所有电台设置读取与修改通过 RS-BA1 串口数据通道传送 IC-705 CI-V 帧。

RS-BA1 属于 Icom 专用网络协议。本项目按公开的逆向协议实现完成报文封装、认证、会话心跳、重传及 CI-V 数据帧转发。实际无线连接仍需在 IC-705 上验证，建议先在稳定的局域网环境中测试。

### IC-705 SkyCAT TCP

IC-705 与 IC-9700 共用 `127.0.0.1:4537` 的受限 `PING/GET/SET` 辅助协议。服务端根据已加载的电台型号使用 CI-V 地址 `A4`，并只允许 IC-705 的 DATA、USB AF/IF、前放、MOD Level 等明确列出的设置。需要使用更新后的 SkyCAT 服务端扩展补丁；无需提供原始 CI-V TCP 转发，也不会开放频率、VFO、SAT 或 PTT 命令。

IC-9700 和 IC-705 的 SkyCAT 连接统一使用 `PING/GET/SET` 辅助协议，并按电台型号严格校验 CI-V 命令白名单。SAT VFO、频率和模式等控制仍由 SkyRoof 负责。

IC-705 的 SAT 控制入口仍会被禁用，因为当前 SAT 窗口使用 IC-9700 专有的 Satellite Mode / D0-D1 命令流程。

## 当前功能

- 顶部功能栏：退出、连接、SAT、前放控制、MOD Level
- 前放独立浮动子窗口：支持 IC-9700 当前选中频段的内置和外置前放独立开关、144/430/1200 MHz 三路独立偏置开关，以及 IC-705 内置前放选择；USB/串口和型号专属扩展后的 SkyCAT TCP 均可使用
- MOD Level 独立浮动子窗口：IC-9700 提供 ACC / USB / LAN，IC-705 提供 USB / WLAN，范围 0–100%
- 连接配置独立弹窗：串口、波特率、IC-705 Wi-Fi、SkyCAT TCP
- 保存最近一次串口配置；主界面连接按钮可一键连接
- 未配置或连接失败时自动打开连接配置并提示修改
- 主界面使用连接按钮 + 状态指示灯显示连接状态
- DATA OFF / DATA 输入控制
- 一键切换 LAN / USB 输入
- USB AF / IF 输出切换
- 保留底部 `COMMUNICATION`，显示最后一次 TX/RX CI-V 帧
- SAT 非模态浮动子窗口：主界面与 SAT 窗口可同时操作
- SAT 模式开关
- RX VFO（D0 / 主 / 下行）频率与模式控制
- TX VFO（D1 / 副 / 上行）频率与模式控制
- 白天 / 黑夜主题切换，默认白天
- 主界面、SAT、前放和 MOD Level 窗口采用响应式布局，根据 WebView 实际可用宽度自动换行、切换单双栏，避免 Windows 高 DPI / 显示缩放下控件挤压或内容被裁切
- Windows 系统显示缩放由 WebView 自动适配；应用内额外放大倍率支持 100% 和 125%，默认 100%，自动保存
- 主界面默认窗口尺寸加大，允许缩至 720×480，并支持拖动调整窗口大小

## 前放 CI-V 控制

前放控制使用与 SAT 相同的独立原生子窗口，主进程独占电台连接，子窗口通过带随机令牌的本机 RPC 执行读写。

- IC-9700：`16 02` 控制电台当前选中频段的 P.AMP 与 EXT-P.AMP 选择（bit 0 / bit 1）。电台自身按频段记忆该选择。应用不读取当前频率，也不切换 VFO；子窗口只显示当前 `16 02` 返回的状态。
- IC-9700 外置前放偏置：`1A 05 0093`、`0094`、`0095` 分别控制 144M、430M、1200M 三路，三路独立读取和开关。
- IC-705：`16 02` 的 `00/01/02` 分别表示 OFF/P.AMP1/P.AMP2。144 MHz 和 430 MHz 频段的文档含义为 `00=OFF`、`01=ON`，没有 P.AMP 档位切换；为避免读取或改变频率，界面始终展示完整三项，并在窗口中注明这项频段限制。
- MOD Level：IC-9700 使用 `1A 05 0112/0113/0114` 分别读写 ACC/USB/LAN MOD Level；IC-705 使用 `1A 05 0116/0117` 分别读写 USB/WLAN MOD Level。所有值均为四位 BCD `0000..0255`，界面换算为 `0..100%`。
- SkyCAT 辅助端口按型号开放前放和 MOD Level 白名单：IC-9700 提供内置/外置 P.AMP 独立开关、三路偏置开关及 ACC/USB/LAN，IC-705 提供 P.AMP 选择及 USB/WLAN。连接仍然不开放频率读取、原始 CI-V、频率/VFO/SAT 写入或 PTT。需要先将本次交付附带的 `SkyCAT-auxiliary-preamp-modlevel.patch` 应用并构建更新后的 SkyCAT `skycatd`，之后两款电台均可通过 SkyCAT TCP 使用前放及 MOD Level 窗口。串口/USB 连接不需要额外的 SkyCAT 修改。

## SkyCAT 服务端扩展

SkyCAT 的 `4537` 辅助服务为 IC-9700 和 IC-705 共用，采用严格的型号专属 CI-V 命令白名单。前放及 MOD Level 控制需要服务端增加两个型号的选择器，并使用对应的 CI-V 地址。补丁文件随本次交付单独提供，在 SkyCAT 仓库根目录执行：

```powershell
# 在 SkyCAT 仓库根目录执行
git apply --check .\SkyCAT-auxiliary-preamp-modlevel.patch
git apply .\SkyCAT-auxiliary-preamp-modlevel.patch
dotnet test SkyCat.sln
```

然后按 SkyCAT 项目的正式发布流程重新构建并替换 `skycatd`。该补丁扩展 IC-9700/IC-705 的受限辅助服务，只增加前放、偏置及 MOD Level 等固定白名单命令，不开放频率查询、任意 CI-V、VFO/SAT 写入或 PTT。

## SAT CI-V 控制

依据 IC-9700 CI-V Reference Guide：

- Satellite mode：`1A 05 5A`，`00=OFF`、`01=ON`
- VFO/侧选择：`07 D0` 选择 MAIN，`07 D1` 选择 SUB
- Operating frequency：读取 `03`，设置 `05`
- Operating mode：读取 `04`，设置 `06`
- 频率按 CI-V 文档定义的 5 字节 BCD 顺序编码

在 IC-9700 卫星模式下，应用层将 D0 作为 RX/下行侧、D1 作为 TX/上行侧，并在每次 SAT 操作结束后恢复到 D0。

## 软件图标

Windows 正式软件图标预留路径为 `build/windows/icon.ico`。后续替换正式 ICO 文件时保持该路径和文件名即可；前端窗口图标同步预留在 `frontend/src/app-icon.ico`。主界面不再在“遥控工作台”标题左侧单独显示 Logo，应用图标由窗口/标题栏图标提供。

## 构建

Windows 环境：

```powershell
go mod tidy
wails build
```

前端资源位于 `frontend/src`；Wails 生成的绑定会由构建流程复制到 `frontend/dist/wailsjs`。

### SAT 独立窗口

顶部 **SAT** 会启动一个真正独立的顶层窗口，可自由拖出主窗口范围，并与主窗口同时操作。由于当前工程采用 Wails v2，SAT 窗口由同一 EXE 启动第二个窗口实例；串口/CI-V 始终只由主实例持有，SAT 实例通过带随机令牌的 `127.0.0.1` 本机 RPC 请求主实例执行卫星控制，从而避免两个进程同时打开同一个串口。关闭主窗口时 SAT 窗口及本机 RPC 会一并结束。

## SkyCAT 独立 TCP 后端（与 SkyRoof / RS-BA1 同时运行）

在设置 → **连接方式** 中可选择原来的串口连接，或
**SkyCAT 独立 TCP 辅助端口**，默认 `127.0.0.1:4537`。

建议的连接方式：

1. RS-BA1 Remote Utility 保持原本的 IC-9700 LAN 连接与虚拟 COM。
2. SkyCAT 独占它当前使用的 CI-V COM 口，启动时启用默认的
   `--switch-port 4537`；SkyRoof 仍使用 SkyCAT CAT `4532`，
   如有需要继续接收 RS-BA1 的被动 LAN 频谱。
3. Remote Control Switch 选择 **SkyCAT TCP**，填写
   `127.0.0.1:4537`，保存后点击连接。

该端口**不同于标准 rigctl 4532**。IC-9700 和 IC-705 均使用受限的 ASCII `PING/GET/SET` 辅助协议；服务端根据型号选择 CI-V 地址及固定选择器。IC-9700 提供 DATA 输入源、USB AF/IF、压缩器、COMP LEVEL、CW 速度、RF POWER、内置/外置前放独立开关、三路外置前放偏置开关及 ACC/USB/LAN MOD Level；IC-705 提供对应的 DATA / USB 设置、前放选择及 USB/WLAN MOD Level。启用前放与 MOD Level 的 SkyCAT TCP 控制前，请先应用本次交付单独提供的 `SkyCAT-auxiliary-preamp-modlevel.patch` 并重新构建 `skycatd`。应用不会读取当前频率。SAT 模式仅可读，**SkyCAT TCP 下的 SAT 窗口、MAIN/SUB VFO、频率和模式修改被禁用**：这些操作仍由 SkyRoof 负责，以避免 Doppler 和卫星模式冲突。

原串口连接仍然可用。新连接不会占用第二个 COM，也不会
增加 RS-BA1 LAN 会话，但所有命令最终仍与 SkyRoof 共用 SkyCAT
的物理 CI-V 和串行事务锁；专用端口不能消除硬件带宽或响应延迟。
切换「LAN」快捷操作仍沿用原逻辑，会开启压缩器；「USB」会关闭压缩器，
操作前请注意当前话音设置。
