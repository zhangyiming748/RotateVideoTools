# Win11 视觉测试清单

界面现代化改造只使用系统自带能力（comctl32 v6 视觉样式、DWM 圆角、DWM 亚克力材质），没有引入任何皮肤库。
开发机是 Windows 10 22H2，因此 **Win11 的 DWM 材质分支还没有在真实 Win11 上验证过**，这份文档就是到时候要逐条确认的事项。

Win10 上的行为是已知的、也是预期内的：**没有毛玻璃**，工作区使用自绘的浅色渐变背景（上浅下深），其余效果（原生主题控件、白色圆角卡片、强调色按钮、悬停反馈）都生效。原因是 Win10 的 `SetWindowCompositionAttribute` 亚克力/模糊接口会把 GDI 绘制的内容整体冲淡（文字几乎不可见，两种模式都试过），所以 Win10 上主动放弃了这条路。

---

## 0. 先提交这些文件

| 文件 | 作用 | 漏掉后的现象 |
| --- | --- | --- |
| `main.go` | 新界面实现 | 编译出来的还是旧界面 |
| `app.manifest` | 引用 comctl32 v6 + DPI 感知 | 编译不报错，但控件退回经典灰色 3D 样式 |
| `app.ico` | 应用图标源文件（绿色旋转箭头） | 无法重新生成图标资源；exe 显示系统默认图标 |
| `rsrc_windows_amd64.syso` | 清单 + 图标的二进制资源（amd64） | 同上，amd64 包没有视觉样式和图标 |
| `rsrc_windows_arm64.syso` | 清单 + 图标的二进制资源（arm64） | 同上，arm64 包没有视觉样式和图标 |

`.gitignore` 目前只忽略 `RotateVideoTools.exe`，不会挡住上面这些文件。

提交并 push 后会自动触发 `.github/workflows/build-windows.yml`，在 Release 的 `latest` 里覆盖式产出 `RotateVideoTools-windows-amd64.exe` 和 `RotateVideoTools-windows-arm64.exe`，工作流本身不需要为了这次改造做任何修改（`.syso` 会按文件名自动匹配架构，两个任务各取所需）。

---

## 1. 先确认系统版本

```powershell
[System.Environment]::OSVersion.Version.Build
```

| Build | 会走哪条分支 | 预期 |
| --- | --- | --- |
| >= 22621（Win11 22H2+） | `DWMWA_SYSTEMBACKDROP_TYPE = 3`（桌面亚克力） | 有毛玻璃 |
| 22000（Win11 21H2） | 回退到 `DWMWA_MICA_EFFECT = 1` | 有云母质感（比亚克力更淡） |
| < 22000（Win10 等） | 不启用材质 | 渐变实底，属于预期 |

判定逻辑在 `main.go` 的 `applyModernEffects`，两种材质接口都失败时会自动退回渐变实底，不会崩、不会黑屏。

---

## 2. 逐项检查表

| # | 检查项 | 通过的标准 |
| --- | --- | --- |
| 1 | 窗口四角 | 是圆角（Win11 系统圆角），不是直角 |
| 2 | 工作区背景 | 卡片以外的区域能透出**模糊**的桌面壁纸（磨砂质感），而不是纯色块 |
| 3 | 标题栏 | 浅色，和界面白底衔接自然（即使系统是深色模式，这里也应该是浅色） |
| 4 | 文字可读性 | 标题、副标题、路径标签、卡片说明文字都清晰；**不能出现整体像蒙了一层白雾、文字几乎看不见** |
| 5 | 方向卡片 | 两张白色圆角卡片，1px 浅灰描边，卡片内文字不被裁切 |
| 6 | 按钮 | 「开始执行」蓝色圆角按钮；悬停变浅蓝；按下更深；执行中变灰且不可点；「浏览」白底圆角按钮，悬停略微变亮 |
| 7 | 输入框 | 长路径可横向滚动；拖动窗口、最小化再还原、被遮挡后重新露出，都不出现残影/黑块/闪烁 |
| 8 | 日志框 | 右侧滚动条可用，日志逐行追加并自动滚到底部 |
| 9 | 功能回归 | 选文件夹 → 开始执行 → 日志出现 ffmpeg 命令 → 结束后原文件被替换为同名 `.mp4` |
| 10 | 标题栏图标 | 左上角是绿色圆角方块 + 白色旋转箭头，不是系统的默认白色窗口图标 |

第 2 项和第 4 项是这次改造的关键：**能看出磨砂 + 文字依然清晰**才算通过。如果只满足其中一个，说明材质和内容合成有问题，按下面对应的方式回退。

---

## 3. 出问题怎么回退（都只改 `applyModernEffects`）

| 现象 | 处理 |
| --- | --- |
| 工作区全黑 / 文字看不清 / 有严重残影 | 删掉 `procDwmExtendFrame.Call(hwnd, ...)` 那一行（保留圆角，界面回到渐变实底） |
| 完全不想用材质 | 在 `applyModernEffects` 开头直接 `return`（只保留浅色标题栏） |
| 圆角显示异常 | 删掉 `procDwmSetWindowAttribute.Call(hwnd, dwmwaCorner, ...)` 那一行 |

改完重新编译即可，Win10 上这套回退方案已经验证过（就是现在的表现）。

记录问题的时候请带上：`winver` 的完整版本号、是不是远程桌面/虚拟机、截图。

---

## 4. 会影响结果的环境因素

- **设置 → 个性化 → 颜色 → 透明效果**：关掉时亚克力会退化成纯色，属于系统行为，不是程序问题。
- **远程桌面 / 虚拟机**：DWM 材质通常不渲染，测毛玻璃请在实体机上测。
- **省电模式 / 部分核显驱动**：可能关闭 DWM 合成特效，同样会让材质消失。
- **高缩放（150%、200%）**：界面会按系统 DPI 放大显示，重点看文字有没有发虚、控件有没有互相压字。

---

## 5. 构建方式（两种都行）

**CI（推荐）**：提交并 push，等 Actions 跑完，从 Release `latest` 直接下载对应架构的 exe。

**本地**：

```powershell
# amd64
$env:CGO_ENABLED="0"; $env:GOOS="windows"; $env:GOARCH="amd64"
go build -trimpath -ldflags "-H windowsgui" -o RotateVideoTools.exe .

# arm64
$env:GOARCH="arm64"
go build -trimpath -ldflags "-H windowsgui" -o RotateVideoTools-arm64.exe .
```

如果之后改了 `app.manifest` 或 `app.ico`，需要重新生成资源对象（否则改的清单/图标不生效）：

```powershell
rsrc -arch amd64 -manifest app.manifest -ico app.ico -o rsrc_windows_amd64.syso
rsrc -arch arm64 -manifest app.manifest -ico app.ico -o rsrc_windows_arm64.syso
```

不要给 `*.syso` 加任何文本类 git 处理规则（例如 `*.syso text`），二进制被换行转换后链接会直接失败。
