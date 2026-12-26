//go:build !darwin && !linux

package projectinstructions

import "fmt"

func loadHierarchy(
	string,
	int,
	loaderHooks,
) ([]discoveredDocument, error) {
	return nil, fmt.Errorf("secure project instruction discovery is unsupported on this platform")
}
