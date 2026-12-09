# 安装

[paddock.ing](https://paddock.ing) 上的下载按钮会按你的设备给出对应的文件。所有文件也都在 [GitHub Releases](https://github.com/ChengAoShen/Paddock/releases/latest)。装桌面 App 就够了：它会在后台跑起自己需要的服务。

## macOS {#macos}

1. 下载 `.dmg`：Apple 芯片或 Intel 版。
2. 打开它，把 Paddock 拖进“应用程序”。

也可以在终端里装（会校验下载文件的签名，装到 /Applications；没有写入权限时装到 ~/Applications）：

```
curl -fsSL https://dl.paddock.ing/latest/install.sh | sh
```

## Windows {#windows}

- 安装包 `paddock-setup-…-amd64.exe`（或 `arm64`），或者
- 便携版 `.zip`：解压后运行 `Paddock.exe`，不用安装。

也可以在 PowerShell 里装：

```
irm https://dl.paddock.ing/latest/install.ps1 | iex
```

## Linux {#linux}

x64 的 `.deb` 或 `.rpm`。ARM 版和 `.tar.gz` 在发布页上。也可以在终端里装，不需要 root（App 装在你的主目录，应用菜单里会有入口）：

```
curl -fsSL https://dl.paddock.ing/latest/install.sh | sh
```

## 手机 {#phone}

- **Android**：下载菜单或发布页里的 `.apk`。
- **iOS**：[TestFlight](https://testflight.apple.com/join/GeKbFY2k) 公开测试版；App Store 版即将上架。

手机 App 不跑 Agent，它和你的电脑配对：见[手机](phone)。

## 只用命令行 {#cli}

没有屏幕的服务器用一个单独的 `paddock` 程序（macOS、Linux、Windows，x64 和 Arm64）：

```
curl -fLo paddock https://dl.paddock.ing/latest/paddock-cli-linux-amd64
chmod +x paddock
```

把 `linux-amd64` 换成 `linux-arm64`、`darwin-arm64`、`darwin-amd64`、`windows-amd64.exe` 或 `windows-arm64.exe` 即可。怎么让它当 Hub：见 [Hub 和机器](hub#headless)。命令一览：见[命令行](cli)。

## 更新 {#updates}

桌面 App 会自己更新，每个下载都校验签名。App 菜单里有“检查更新”（Windows 和 Linux 在“帮助”菜单里）。命令行程序用 `paddock update` 更新。

## 从源码运行 {#source}

需要 Go 1.27 或更新版本：在[仓库](https://github.com/ChengAoShen/Paddock)的克隆里运行 `cd app && go tool mygo dev`。
