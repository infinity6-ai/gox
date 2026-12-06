package godevgomod

import "context"

type DepSetVersion struct {
	Gomod         string
	Prefix        string
	TargetVersion string
}

func (d *DepSetVersion) Execute(ctx context.Context) error {
	return nil
}
