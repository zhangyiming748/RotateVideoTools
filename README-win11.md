# Win11 视觉测试清单

界面现代化改造只使用系统自带能力（comctl32 v6 视觉样式、DWM 圆角、逐显示器 DPI 感知），没有引入任何皮肤库。
开发机是 Windows 10 22H2，因此 **Win11 的 DWM 圆角分支还没有在真实 Win11 上验证过**，这份文档就是到时候要逐条确认的事项。

**毛玻璃（亚克力 / 云母）已移除。** 早期版本在 Win11 上用 `DwmExtendFrameIntoClientArea` 把工作区交给 DWM 渲染材质，
结果是 GDI 绘制的文字和卡片全部参与 alpha 合成：灰色小字被冲淡到几乎看不见、强调色按钮发白。
在 200% 缩放的真机上确认过这个问题，所以现在工作区固定用自绘的浅色渐变实底，
只保留圆角窗口和浅色标题栏。文字因此保持 ClearType 的清晰度。

---

## 0. 先提交这些文件

| 文件 | 作用 | 漏掉后的现象 |
| --- | --- | --- |
| `main.go` | 新界面实现 | 编译出来的还是旧界面 |
| `app.manifest` | 引用 comctl32 v6 + 逐显示器 DPI 感知（PerMonitorV2） | 编译不报错，但控件退回经典灰色 3D 样式，高分屏下界面还会被位图拉伸发虚 |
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
| >= 22000（Win11） | 设置 `DWMWA_WINDOW_CORNER_PREFERENCE` | 窗口是系统圆角 |
| < 22000（Win10 等） | 只用浅色标题栏 | 直角窗口，属于预期 |

判定逻辑在 `main.go` 的 `applyModernEffects`，两个分支都只影响窗口外观，不影响内容绘制。

---

## 2. 逐项检查表

| # | 检查项 | 通过的标准 |
| --- | --- | --- |
| 1 | 窗口四角 | Win11 上是圆角，不是直角 |
| 2 | 工作区背景 | 自绘的浅色渐变实底（上浅下深），不透明，不出现残影或色块 |
| 3 | 标题栏 | 浅色，和界面白底衔接自然（即使系统是深色模式，这里也应该是浅色） |
| 4 | 文字可读性 | 标题、副标题、路径标签、卡片说明文字都清晰深色；**不能出现整体像蒙了一层白雾、文字几乎看不见** |
| 5 | 方向卡片 | 两张白色圆角卡片，1px 浅灰描边，卡片内文字不被裁切 |
| 6 | 按钮 | 「开始执行」绿色圆角按钮；悬停变浅绿；按下更深；执行中变灰且不可点；「浏览」白底圆角按钮，悬停略微变亮 |
| 7 | 输入框 | 长路径可横向滚动；拖动窗口、最小化再还原、被遮挡后重新露出，都不出现残影/黑块/闪烁 |
| 8 | 日志框 | 右侧滚动条可用，日志逐行追加并自动滚到底部 |
| 9 | 功能回归 | 选文件夹 → 开始执行 → 日志出现 ffmpeg 命令 → 结束后原文件被替换为同名 `.mp4` |
| 10 | 标题栏图标 | 左上角是绿色圆角方块 + 白色旋转箭头，不是系统的默认白色窗口图标 |
| 11 | 缩放 | 150% / 200% 下字号随 DPI 放大、文字锐利不发虚；把窗口拖到不同缩放的显示器，字体与布局会按新 DPI 重建 |
| 12 | 调整大小 | 可以拖动边框缩放、可以点最大化，最大化后卡片横向拉伸、日志框填满剩余高度，最小尺寸不小于初始布局 |

第 4 项和第 11 项是这次改造的关键：**文字清晰 + 高 DPI 下字号不缩水**才算通过。

---

## 3. 出问题怎么回退（都只改 `applyModernEffects`）

| 现象 | 处理 |
| --- | --- |
| 圆角显示异常 | 删掉 `procDwmSetWindowAttribute.Call(hwnd, dwmwaCorner, ...)` 那一行 |
| 完全不想要 Win11 专属效果 | 在 `applyModernEffects` 开头直接 `return`（只保留浅色标题栏） |
| 文字又发虚了 | 检查是否有代码重新启用了 `DwmExtendFrameIntoClientArea`：工作区一旦变成透明材质，GDI 文字就会被 alpha 合成冲淡 |

改完重新编译即可。

记录问题的时候请带上：`winver` 的完整版本号、是不是远程桌面/虚拟机、缩放比例、截图。

---

## 4. 会影响结果的环境因素

- **远程桌面 / 虚拟机**：DWM 圆角可能不渲染，属于系统行为。
- **高缩放（150%、200%）**：界面按窗口所在显示器的 DPI 绘制，重点看字号有没有跟着放大、文字有没有发虚、控件有没有互相压字。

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
