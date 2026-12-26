//go:build !darwin

package builtin

import (
	"context"
	"os"

	"easycode/internal/domain"
)

type gitRepositoryIdentity struct{}

type gitRepository struct {
	identity gitRepositoryIdentity
	prefix   string
	limited  bool
}

func openGitRepository(context.Context, *Workspace, func(context.Context, *os.File) error, *gitObservation) (*gitRepository, error) {
	return nil, domain.GitUnsupported
}

func (*gitRepository) close() {}

func (*gitRepository) checkScope(context.Context) error { return domain.GitUnsupported }

func (*gitRepository) nestedBoundary(context.Context, string) (string, error) {
	return "", domain.GitUnsupported
}

func (*gitRepository) gitDiskRules(context.Context, []string) ([]readFileState, error) {
	return nil, domain.GitUnsupported
}

func (*gitRepository) run(context.Context, []byte, int, ...string) ([]byte, bool, error) {
	return nil, false, domain.GitUnsupported
}
