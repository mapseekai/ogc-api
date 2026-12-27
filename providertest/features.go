// Package providertest checks application providers against OGC API contracts
// using caller-supplied data. It starts no server and requires no test framework.
package providertest

import (
	"context"
	"errors"
	"fmt"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
	"github.com/mapseekai/ogc-api/internal/errutil"
)

// CheckFeatures compares a stable fixture's complete ordered result with wantIDs.
// Use string IDs and a first-page request built with features.ParseQuery and the
// service's options. Pass offset=0 to test offset pagination instead of cursors.
// Every nonterminal page must contain at least one item in this fixture.
//
// The check reads all pages, looks up each ID separately and probes early Close
// and cancellation on fresh iterators. A nonempty fixture must return an error
// matching context.Canceled from Next when its context is already canceled.
// It checks CRS acknowledgements, not coordinate transformations. The caller
// owns the service, supplies the deadline and must keep the fixture immutable.
func CheckFeatures(ctx context.Context, service features.Service, request features.Request, wantIDs ...string) error {
	if service.Reader == nil || request.CollectionID == "" || request.ItemID != "" || request.Query.Limit == 0 ||
		request.Query.Cursor != "" || request.Query.Offset != nil && *request.Query.Offset != 0 {
		return errors.New("expected a feature reader and a first-page collection request with a positive limit")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkEarlyClose(ctx, service.Reader, request, len(wantIDs) > 0); err != nil {
		return err
	}

	var crs common.CRS
	if service.Options.CRS != nil {
		crs = request.Query.OutputCRS
	}
	for start := 0; ; {
		page, err := service.Reader.Items(ctx, request)
		if err != nil {
			return fmt.Errorf("items at %d: %w", start, errors.Join(err, page.Close()))
		}
		n, err := checkPage(ctx, page, request.Query.Limit, crs, wantIDs, start)
		if err != nil {
			return fmt.Errorf("page at %d: %w", start, err)
		}
		start += n
		if start == len(wantIDs) {
			if page.NextCursor != "" || page.NextOffset != nil {
				return errors.New("unexpected continuation after final feature")
			}
			break
		}
		if n == 0 {
			return fmt.Errorf("empty page before expected feature %q", wantIDs[start])
		}
		if request.Query.Offset != nil {
			if page.NextCursor != "" || page.NextOffset == nil || *page.NextOffset != uint64(start) {
				return fmt.Errorf("expected next offset %d", start)
			}
			request.Query.Offset = page.NextOffset
		} else {
			if page.NextOffset != nil || page.NextCursor == "" {
				return fmt.Errorf("expected cursor after %d features", start)
			}
			request.Query.Cursor = page.NextCursor
		}
	}

	for _, id := range wantIDs {
		item, err := service.Reader.Item(ctx, features.Request{
			CollectionID: request.CollectionID, ItemID: id, Query: features.Query{OutputCRS: request.Query.OutputCRS},
		})
		if err != nil {
			return fmt.Errorf("item %q: %w", id, err)
		}
		if item.ID != id || item.CRS != crs {
			return fmt.Errorf("item %q: got ID %v and CRS %q, want CRS %q", id, item.ID, item.CRS.URI, crs.URI)
		}
	}
	return ctx.Err()
}

func checkEarlyClose(ctx context.Context, reader features.Reader, request features.Request, nonempty bool) (resultErr error) {
	page, err := reader.Items(ctx, request)
	if err = errors.Join(err, page.Close()); err != nil {
		return fmt.Errorf("close before first read: %w", err)
	}
	if page.Items == nil {
		return errors.New("missing iterator before early close")
	}
	if !nonempty {
		return nil
	}

	page, err = reader.Items(ctx, request)
	if err != nil {
		return fmt.Errorf("open for cancellation: %w", errors.Join(err, page.Close()))
	}
	if page.Items == nil {
		return errors.New("missing iterator for cancellation")
	}
	defer func() { resultErr = errors.Join(resultErr, page.Close()) }()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = page.Items.Next(canceled)
	if !errors.Is(err, context.Canceled) {
		return errors.Join(errors.New("expected Next to return context.Canceled"), err)
	}
	return ctx.Err()
}

func checkPage(ctx context.Context, page features.Page, limit uint64, crs common.CRS, ids []string, start int) (n int, err error) {
	defer func() { err = errors.Join(err, page.Close()) }()
	if page.Items == nil {
		return 0, errors.New("missing iterator")
	}
	if page.CRS != crs {
		return 0, fmt.Errorf("got CRS %q, want %q", page.CRS.URI, crs.URI)
	}
	if page.NumberMatched != nil && *page.NumberMatched != uint64(len(ids)) {
		return 0, fmt.Errorf("numberMatched is %d, want %d", *page.NumberMatched, len(ids))
	}
	for {
		item, err := page.Items.Next(ctx)
		if errutil.IsEOF(err) {
			return n, nil
		}
		if err != nil {
			return n, fmt.Errorf("next: %w", err)
		}
		if uint64(n) >= limit || start+n >= len(ids) {
			return n, fmt.Errorf("unexpected extra feature at %d", start+n)
		}
		if item.ID != ids[start+n] {
			return n, fmt.Errorf("got ID %v, want %q", item.ID, ids[start+n])
		}
		if item.CRS != (common.CRS{}) && item.CRS != crs {
			return n, fmt.Errorf("feature %v CRS disagrees with page", item.ID)
		}
		n++
	}
}
