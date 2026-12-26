package transport

import (
	"compress/flate"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
)

// FailureKind 仅标注可由传输层确认的失败，不携带底层错误或服务数据。
type FailureKind uint8

const (
	FailureUnknown FailureKind = iota
	FailureCancelled
	FailureTimeout
	FailureTLS
	FailureConnect
	FailureProtocol
)

// Failure 区分握手响应、请求写入和其余读写错误。
type Failure struct {
	Kind          FailureKind
	UpgradeStatus int
	Write         bool
}

// InspectFailure 只按类型与已知哨兵归类，握手原始错误不会离开连接器。
func InspectFailure(err error) Failure {
	var open *wsOpenError
	if errors.As(err, &open) {
		return open.evidence
	}
	return Failure{Kind: failureKind(err), Write: errors.Is(err, errWSWrite) || errors.Is(err, errWSWriteTimeout)}
}

func failureKind(err error) FailureKind {
	var timeout net.Error
	var verify *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var alert tls.AlertError
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	switch {
	case errors.Is(err, context.Canceled):
		return FailureCancelled
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, errOpeningTimeout), IsIdleTimeout(err),
		errors.Is(err, errWSWriteTimeout), errors.As(err, &timeout) && timeout.Timeout():
		return FailureTimeout
	case errors.Is(err, http.ErrSchemeMismatch), errors.As(err, &verify), errors.As(err, &record), errors.As(err, &alert),
		errors.As(err, &unknown), errors.As(err, &invalid), errors.As(err, &host):
		return FailureTLS
	case errors.Is(err, errProbeResponse), errors.Is(err, errWSFrame), IsEventTooLarge(err), corruptEncoding(err):
		return FailureProtocol
	case connectionUnavailable(err):
		return FailureConnect
	default:
		return FailureUnknown
	}
}

func connectionUnavailable(err error) bool {
	var operation *net.OpError
	var dns *net.DNSError
	return errors.As(err, &dns) || (errors.As(err, &operation) && operation.Op == "dial")
}

func corruptEncoding(err error) bool {
	var corrupt flate.CorruptInputError
	return errors.Is(err, gzip.ErrHeader) || errors.Is(err, gzip.ErrChecksum) || errors.As(err, &corrupt)
}
