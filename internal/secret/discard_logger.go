package secret

// DiscardLogger 适配第三方格式化日志接口，阻止已解封的凭据和外部诊断原文进入进程输出。
// 既不格式化参数，也不转交给应用日志。仅在调用第三方库时显式选用。
type DiscardLogger struct{}

func (DiscardLogger) Debugf(string, ...any) {}
func (DiscardLogger) Warnf(string, ...any)  {}
func (DiscardLogger) Errorf(string, ...any) {}
