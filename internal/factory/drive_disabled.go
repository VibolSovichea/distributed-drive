//go:build !gdrive

package factory

import (
	"context"
	"fmt"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/node"
	"github.com/VibolSovichea/distributed-drive/internal/provider"
)

// drive has no state in the default build (ADR-09).
type drive struct{}

func newDrive() drive { return drive{} }

var errDriveNotCompiled = fmt.Errorf(
	"%w: Google Drive support is not compiled in; rebuild with -tags gdrive",
	node.ErrNoClient)

func (f *Factory) AuthorizeURL(string) (string, error) {
	return "", errDriveNotCompiled
}

func (f *Factory) Exchange(context.Context, string, string) error {
	return errDriveNotCompiled
}

func (f *Factory) openDrive(context.Context, metadata.Node) (provider.StorageNode, error) {
	return nil, errDriveNotCompiled
}
