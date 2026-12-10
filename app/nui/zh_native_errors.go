package nui

// The Chinese of the plain words for raw errors (errplain.go): added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"The machine refused the SSH sign-in. Check the user name, and that it accepts your key or password.":                                           "这台机器拒绝了 SSH 登录。请检查用户名，以及它是否接受你的密钥或密码。",
		"The machine's SSH host key changed since it was trusted. If it was reinstalled, remove its old line from ~/.ssh/known_hosts and add it again.": "这台机器的 SSH 主机密钥和信任时不一样了。如果它重装过，请从 ~/.ssh/known_hosts 删掉它的旧记录，再添加一次。",
		"The SSH connection failed while it was being set up. Check that SSH is running on the machine and try again.":                                  "SSH 连接在建立时失败了。请确认那台机器上的 SSH 在运行，然后重试。",
		"Paddock's background service did not start. Quit and open Paddock again; the log has the details.":                                             "Paddock 的后台服务没有启动。请退出并重新打开 Paddock；详情见日志。",
		"Paddock's background service is not running on this machine. Quit and open Paddock again.":                                                     "本机上 Paddock 的后台服务没有在运行。请退出并重新打开 Paddock。",
		"Another Paddock Hub is already running with this data folder.":                                                                                 "已有另一个 Paddock Hub 在用这个数据文件夹运行。",
		"This Hub's identity changed (it may have been reinstalled). Join it again with a new code.":                                                    "这个 Hub 的身份变了（可能重装过）。请用新的配对码重新加入。",
		"The Hub refused this device. Get a new code on the Hub and try again.":                                                                         "Hub 拒绝了这台设备。请在 Hub 上获取新的配对码后重试。",
		"No Hub was found on this network. Check that both are on the same network, or type the code.":                                                  "在这个网络里没找到 Hub。请确认两台设备在同一网络，或者手动输入配对码。",
		"The machine {0} is not connected to this Hub.":                                                                                                 "机器 {0} 没有连接到这个 Hub。",
		"The downloaded update did not check out, so it was not installed. Try again.":                                                                  "下载的更新没通过校验，所以没有安装。请重试。",
		"Paddock could not check for updates. Check the network and try again.":                                                                         "Paddock 查不到更新。请检查网络后重试。",
		"The Claude sign-in has expired and could not be renewed. Sign in again to keep using this account.":                                            "Claude 登录已过期，无法自动续期。请重新登录，才能继续使用这个订阅。",
		"No Claude sign-in was found. Run claude /login, or sign in from Subscriptions.":                                                                "没找到 Claude 登录。请运行 claude /login，或在订阅页登录。",
		"The ChatGPT sign-in needs renewing. Run codex login, or sign in again from Subscriptions.":                                                     "ChatGPT 登录需要续期。请运行 codex login，或在订阅页重新登录。",
		"The Grok sign-in has expired. Run grok login again.":                                                                                           "Grok 登录已过期。请重新运行 grok login。",
		"The provider is limiting requests right now. Paddock tries again shortly.":                                                                     "服务商暂时在限制请求。Paddock 稍后会再试。",
		"The provider refused the sign-in or key. Sign in again, or check the key.":                                                                     "服务商拒绝了这个登录或密钥。请重新登录，或检查密钥。",
		"The provider refused access for this account.":                                                                                                 "服务商拒绝了这个账号的访问。",
		"The provider is overloaded or down right now. Try again in a little while.":                                                                    "服务商现在过载或不可用。请稍后再试。",
		"The provider had an error on its side. Try again in a little while.":                                                                           "服务商那边出错了。请稍后再试。",
		"That machine name could not be found. Check the spelling, or use its IP address.":                                                              "找不到这个机器名。请检查拼写，或改用 IP 地址。",
		"The machine cannot be reached from here. Check that it is on and on the same network (or VPN).":                                                "从这里连不到那台机器。请确认它已开机，并在同一网络（或 VPN）里。",
		"Nothing answered at that address. Check that the machine is on and Paddock or SSH is running there.":                                           "这个地址没有回应。请确认那台机器已开机，且 Paddock 或 SSH 在运行。",
		"It took too long to answer. Check the network and try again.":                                                                                  "等待回应超时。请检查网络后重试。",
		"The connection was cut off. Try again; if it keeps happening, check the network.":                                                              "连接中断了。请重试；如果一直这样，请检查网络。",
		"The secure connection could not be verified. A proxy or the system clock may be the cause.":                                                    "无法验证安全连接。可能是代理或系统时间的问题。",
		"The request was cancelled.": "请求已取消。",
		"The answer could not be read. The other side may run another version of Paddock; update it there.": "读不懂对方的回应。对方可能运行着别的 Paddock 版本；请在那边更新。",
		"{0} is not installed on this machine, or not on its PATH.":                                         "本机没有安装 {0}，或它不在 PATH 里。",
		"The disk is full. Free some space and try again.":                                                  "磁盘已满。请腾出空间后重试。",
		"The port is already used by another program.":                                                      "这个端口已被别的程序占用。",
		"The system ran out of open files. Quit and open Paddock again.":                                    "系统打开的文件数用完了。请退出并重新打开 Paddock。",
		"Paddock is not allowed to do that here. Check the folder's permissions.":                           "Paddock 在这里没有权限这样做。请检查文件夹的权限。",
		"A file or folder Paddock needed is not there.":                                                     "Paddock 需要的文件或文件夹不在了。",
	} {
		zhNative[en] = zh
	}
}
