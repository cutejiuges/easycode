//go:build !darwin

package stdio

import "context"

func start(context.Context, Program, *Preparation) (*Process, error) { return nil, errStart }
