package tool

import (
	"errors"

	"easycode/internal/domain"
)

// ValidateNativeCallInput 单向核对原生调用与 O，不从规范参数反向构造 Provider 请求。
func ValidateNativeCallInput(original Invocation, family domain.ProviderFamily, name string, callID ProviderCallID, wire ProviderWireKind, arguments []byte) error {
	if original.Validate() != nil || !family.Valid() || original.ProviderCallID() != callID || original.WireKind() != wire {
		return errors.New("native call identity mismatch")
	}
	if m, ok := original.MCP(); ok {
		d := m.input.Definition()
		args, err := d.input.arguments(arguments)
		if err != nil || name != d.identity.ModelName() || !args.Equal(m.input.data.arguments) {
			return errMCPArguments
		}
		return nil
	}
	ready, err := DecodeNativeCall(family, name, wire, callID, arguments)
	if err != nil {
		return errors.New("invalid native call input")
	}
	inv, err := NewInvocation(original.InvocationID(), ready)
	if err != nil || !inv.Equal(original) {
		return errors.New("native call input differs from original ready")
	}
	return nil
}
