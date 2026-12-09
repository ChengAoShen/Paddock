package netproxy

import "golang.org/x/sys/windows/registry"

// readSystem reads the user's Internet settings (the proxy of Windows'
// Settings > Network > Proxy).
func readSystem() sysConf {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return sysConf{}
	}
	defer k.Close()
	var c sysConf
	if on, _, err := k.GetIntegerValue("ProxyEnable"); err == nil && on != 0 {
		server, _, _ := k.GetStringValue("ProxyServer")
		override, _, _ := k.GetStringValue("ProxyOverride")
		c = parseWinProxy(server, override)
	}
	if pac, _, err := k.GetStringValue("AutoConfigURL"); err == nil && pac != "" {
		c.PAC = pac
	}
	return c
}
