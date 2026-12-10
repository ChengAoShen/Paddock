package nui

// The Chinese of the import dialog's progress and its stopped-halfway
// message: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Imported {0} of {1}": "已导入 {0} / {1}",
		"Imported {0} of {1} before it stopped. They stay imported; select the rest to try again.": "导入到一半中断了：已导入 {0} / {1}。已导入的会保留，重新选择剩下的再试一次。",
	} {
		zhNative[en] = zh
	}
}
