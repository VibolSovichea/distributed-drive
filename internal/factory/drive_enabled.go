//go:build gdrive

package factory

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/oauth2"

	"github.com/VibolSovichea/distributed-drive/internal/gdrive"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/node"
	"github.com/VibolSovichea/distributed-drive/internal/provider"
)

// drive is the Google Drive state that only exists in a gdrive build (ADR-09).
type drive struct {
	tokenStores map[string]gdrive.TokenStore
}

func newDrive() drive {
	return drive{tokenStores: make(map[string]gdrive.TokenStore)}
}

func (f *Factory) AuthorizeURL(state string) (string, error) {
	return gdrive.Authorize(f.authConfig(), state)
}

func (f *Factory) Exchange(ctx context.Context, code, state string) error {

	nodeID, err := f.nodeIDFromState(state)
	if err != nil {
		return err
	}

	store, err := f.tokenStore(nodeID)
	if err != nil {
		return err
	}

	token, err := gdrive.Exchange(ctx, f.authConfig(), code, state)
	if err != nil {
		return err
	}

	if err := store.Save(ctx, token); err != nil {
		return err
	}

	f.mu.Lock()
	delete(f.tokenStores, nodeID)
	f.mu.Unlock()

	return nil
}

func (f *Factory) authConfig() gdrive.AuthConfig {
	return gdrive.AuthConfig{
		ClientID:     f.opts.GoogleClientID,
		ClientSecret: f.opts.GoogleClientSecret,
		RedirectURI:  f.opts.GoogleRedirectURI,
	}
}

func (f *Factory) openDrive(ctx context.Context, n metadata.Node) (provider.StorageNode, error) {
	if len(f.opts.TokenKey) == 0 {

		return nil, fmt.Errorf("%w: no token encryption key is configured, "+
			"so a Google credential cannot be stored safely", node.ErrNoClient)
	}
	if !f.googleConfigured() {
		return nil, fmt.Errorf("%w: the Google OAuth client id and secret are not configured",
			node.ErrNoClient)
	}

	store, err := f.tokenStore(n.ID)
	if err != nil {
		return nil, err
	}

	if _, loadErr := store.Load(ctx); loadErr != nil {
		if errors.Is(loadErr, gdrive.ErrNoToken) {

			return nil, fmt.Errorf("%w: %s has no stored credential: %w",
				node.ErrUnauthorized, n.Name, loadErr)
		}

		return nil, fmt.Errorf("%w: read the stored credential: %w", node.ErrNoClient, loadErr)
	}

	source := gdrive.NewTokenSource(ctx, f.authConfig(), store)

	client, err := gdrive.New(gdrive.Options{
		TokenSource: source,
		Account:     n.Name,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: build a Drive client: %w", node.ErrNoClient, err)
	}

	return client, nil
}

func (f *Factory) googleConfigured() bool {
	return strings.TrimSpace(f.opts.GoogleClientID) != "" &&
		strings.TrimSpace(f.opts.GoogleClientSecret) != ""
}

func (f *Factory) tokenStore(nodeID string) (gdrive.TokenStore, error) {
	if strings.TrimSpace(f.opts.TokenDir) == "" {
		return nil, fmt.Errorf("%w: no token directory is configured", node.ErrNoClient)
	}
	if err := validateIDSegment(nodeID); err != nil {
		return nil, err
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if store, ok := f.tokenStores[nodeID]; ok {
		return store, nil
	}

	path := filepath.Join(f.opts.TokenDir, nodeID+".token")

	store, err := gdrive.NewFileTokenStore(path, f.opts.TokenKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", node.ErrNoClient, err)
	}

	f.tokenStores[nodeID] = store
	return store, nil
}

func (f *Factory) TokenSourceFor(ctx context.Context, nodeID string) (oauth2.TokenSource, error) {
	store, err := f.tokenStore(nodeID)
	if err != nil {
		return nil, err
	}
	return gdrive.NewTokenSource(ctx, f.authConfig(), store), nil
}
