package features

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/internal/errutil"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
	"github.com/mapseekai/ogc-api/response"
)

// ErrFeatureTooLarge indicates that a feature exceeds the per-feature byte limit.
// Use errors.Is on EncodeFeature errors and errors reading a Stream body.
var ErrFeatureTooLarge = errors.New("feature exceeds response limit")

// ErrCollectionTooLarge indicates that a complete FeatureCollection exceeds its byte budget.
var ErrCollectionTooLarge = errors.New("feature collection exceeds response limit")

// EncodeFeature validates and encodes one feature, with bounded raw geometry/property inputs.
// maxBytes limits the encoded feature, not a complete collection. Zero is not unlimited.
func EncodeFeature(feature Feature, maxBytes int) ([]byte, error) {
	return encodeFeature(feature, maxBytes, false, common.CRS{})
}

func encodeFeature(feature Feature, maxBytes int, strict bool, pageCRS common.CRS) ([]byte, error) {
	if maxBytes <= 0 || len(feature.Geometry) > maxBytes || len(feature.Properties) > maxBytes {
		return nil, ErrFeatureTooLarge
	}
	if feature.Type == "" {
		feature.Type = "Feature"
	}
	if feature.Type != "Feature" {
		return nil, fmt.Errorf("provider returned a non-feature")
	}
	if pageCRS != (common.CRS{}) {
		// newCollectionStream already validated the page's immutable CRS.
		if feature.CRS != (common.CRS{}) && feature.CRS != pageCRS {
			return nil, fmt.Errorf("provider feature CRS differs from page CRS")
		}
		feature.CRS = pageCRS
	} else if feature.CRS != (common.CRS{}) {
		if err := feature.CRS.Validate(); err != nil {
			return nil, fmt.Errorf("provider feature CRS: %w", err)
		}
	}
	if len(feature.Geometry) > 0 && !bytes.Equal(bytes.TrimSpace(feature.Geometry), []byte("null")) {
		if strict || feature.CRS != (common.CRS{}) {
			crs := feature.CRS
			if strict && crs == (common.CRS{}) && feature.BBox != nil {
				crs = geographicCRS(len(feature.BBox) / 2)
			}
			if err := validateOutputGeometry(feature.Geometry, &crs, 1, strict, feature.CRS != (common.CRS{})); err != nil {
				return nil, err
			}
		} else {
			var geometry struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(feature.Geometry, &geometry) != nil || geometry.Type == "" {
				return nil, fmt.Errorf("provider returned invalid geometry")
			}
		}
	}
	if len(feature.Properties) > 0 {
		data := bytes.TrimSpace(feature.Properties)
		if !json.Valid(data) || !(data[0] == '{' || bytes.Equal(data, []byte("null"))) {
			return nil, fmt.Errorf("provider returned invalid feature properties")
		}
	}
	switch feature.ID.(type) {
	case nil, string, json.Number, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
	default:
		return nil, fmt.Errorf("provider returned invalid feature id type")
	}

	if feature.BBox != nil {
		var err error
		if feature.CRS == (common.CRS{}) {
			err = common.ValidateBBox(feature.BBox, true)
		} else {
			err = feature.CRS.ValidateBBox(feature.BBox)
		}
		if err != nil {
			return nil, fmt.Errorf("provider feature bbox: %w", err)
		}
	}
	if err := featureBudget(feature, maxBytes); err != nil {
		if errors.Is(err, jsonutil.ErrTooLarge) {
			return nil, ErrFeatureTooLarge
		}
		return nil, err
	}
	data, err := json.Marshal(feature)
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, ErrFeatureTooLarge
	}
	return data, nil
}

// EncodeCollection consumes and closes page, including on cancellation or failure.
// It returns no bytes unless every feature, the metadata and Close succeed.
// All limits must be positive. Use Stream to avoid buffering a complete page.
func EncodeCollection(ctx context.Context, page Page, links []common.Link, limit uint64, maxFeatureBytes, maxBytes int) (data []byte, err error) {
	if links == nil {
		links = []common.Link{}
	}
	if maxBytes <= 0 || jsonutil.CheckSize(links, maxBytes) != nil {
		return nil, errors.Join(ErrCollectionTooLarge, page.Close())
	}
	stream, err := newCollectionStream(ctx, page, links, limit, min(maxFeatureBytes, maxBytes))
	if err != nil {
		return nil, errors.Join(err, page.Close())
	}
	defer func() {
		if closeErr := stream.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			data = nil
		}
	}()
	stream.validateGeometry = true
	data, err = io.ReadAll(io.LimitReader(stream, min(int64(maxBytes), math.MaxInt64-1)+1))
	if len(data) > maxBytes || maxBytes < maxFeatureBytes && errors.Is(err, ErrFeatureTooLarge) {
		return nil, ErrCollectionTooLarge
	}
	return data, err
}

// Stream transfers Page ownership into a pull-based GeoJSON response without goroutines.
// A read buffers at most one encoded feature. Later iterator/encoding failures abort
// the stream and must be recorded by the transport via Plan.Finish, never replaced with 200 JSON.
// The caller must close the original page if this constructor returns an error.
func Stream(ctx context.Context, page Page, links []common.Link, limit uint64, maxFeatureBytes int) (response.Payload, error) {
	stream, err := newCollectionStream(ctx, page, links, limit, maxFeatureBytes)
	if err != nil {
		return response.Payload{}, err
	}
	return response.Stream(common.GeoJSON, stream, response.UnknownLength), nil
}

func newCollectionStream(ctx context.Context, page Page, links []common.Link, limit uint64, maxFeatureBytes int) (*collectionStream, error) {
	if page.Items == nil || limit == 0 || maxFeatureBytes <= 0 {
		return nil, fmt.Errorf("invalid feature stream contract")
	}
	if page.CRS != (common.CRS{}) {
		if err := page.CRS.Validate(); err != nil {
			return nil, fmt.Errorf("provider page CRS: %w", err)
		}
	}
	stream := &collectionStream{ctx: ctx, page: page, links: links, limit: limit, maxBytes: maxFeatureBytes,
		buffer: []byte(`{"type":"FeatureCollection","features":[`), timestamp: time.Now().UTC()}
	return stream, nil
}

type collectionStream struct {
	ctx              context.Context
	page             Page
	links            []common.Link
	limit            uint64
	maxBytes         int
	validateGeometry bool
	hasPendingComma  bool
	buffer           []byte
	offset           int
	count            uint64
	isComplete       bool
	isClosed         bool
	timestamp        time.Time
	failure          error
}

func (s *collectionStream) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if s.isClosed {
		return 0, io.ErrClosedPipe
	}
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	if s.failure != nil {
		return 0, s.failure
	}
	for s.offset == len(s.buffer) {
		if s.isComplete {
			return 0, io.EOF
		}
		if err := s.advance(); err != nil {
			s.failure = err
			return 0, err
		}
	}
	if s.hasPendingComma {
		s.hasPendingComma = false
		dst[0] = ','
		return 1, nil
	}
	n := copy(dst, s.buffer[s.offset:])
	s.offset += n
	return n, nil
}

func (s *collectionStream) Close() error {
	if s.isClosed {
		return nil
	}
	s.isClosed = true
	s.buffer = nil
	return s.page.Close()
}

func (s *collectionStream) advance() error {
	feature, err := s.page.Items.Next(s.ctx)
	if errutil.IsEOF(err) {
		if s.page.NumberMatched != nil && *s.page.NumberMatched < s.count {
			return fmt.Errorf("provider numberMatched is smaller than numberReturned")
		}
		tail := struct {
			Links          []common.Link `json:"links"`
			NumberReturned uint64        `json:"numberReturned"`
			NumberMatched  *uint64       `json:"numberMatched,omitempty"`
			Timestamp      time.Time     `json:"timeStamp"`
		}{s.links, s.count, s.page.NumberMatched, s.timestamp}
		data, err := json.Marshal(tail)
		if err != nil {
			return err
		}
		s.buffer = append([]byte("],"), data[1:]...)
		s.offset = 0
		s.isComplete = true
		return nil
	}
	if err != nil {
		return err
	}
	if s.count >= s.limit {
		return fmt.Errorf("provider exceeded requested feature limit")
	}
	data, err := encodeFeature(feature, s.maxBytes, s.validateGeometry, s.page.CRS)
	if err != nil {
		return err
	}
	s.hasPendingComma = s.count > 0
	s.buffer = data
	s.offset = 0
	s.count++
	return nil
}

// Keep this typed hot path in step with Feature and common.Link JSON fields.
// The reference-encoding tests cover the budget at exact encoded boundaries.
func featureBudget(feature Feature, maximum int) error {
	budget := jsonutil.Budget(maximum)
	if err := budget.Take(len(`{"type":"Feature","geometry":,"properties":}`)); err != nil {
		return err
	}
	if err := budget.Raw(feature.Geometry); err != nil {
		return err
	}
	if err := budget.Raw(feature.Properties); err != nil {
		return err
	}
	if feature.ID != nil {
		if err := budget.Take(len(`,"id":`)); err != nil {
			return err
		}
		if err := budget.Value(feature.ID); err != nil {
			return err
		}
	}
	if len(feature.BBox) > 0 {
		if err := budget.Take(len(`,"bbox":`)); err != nil {
			return err
		}
		if err := budget.Value(feature.BBox); err != nil {
			return err
		}
	}
	if len(feature.Links) == 0 {
		return nil
	}
	if len(feature.Links) > maximum/len(`{"href":"","rel":""}`) {
		return jsonutil.ErrTooLarge
	}
	if err := budget.Take(len(`,"links":[]`)); err != nil {
		return err
	}
	for i, link := range feature.Links {
		if i > 0 {
			if err := budget.Take(1); err != nil {
				return err
			}
		}
		if err := budget.Take(len(`{"href":,"rel":}`)); err != nil {
			return err
		}
		if err := budget.String(link.Href); err != nil {
			return err
		}
		if err := budget.String(link.Rel); err != nil {
			return err
		}
		for _, field := range []struct{ prefix, value string }{{`,"type":`, link.Type}, {`,"title":`, link.Title}} {
			if field.value == "" {
				continue
			}
			if err := budget.Take(len(field.prefix)); err != nil {
				return err
			}
			if err := budget.String(field.value); err != nil {
				return err
			}
		}
		if link.Templated {
			if err := budget.Take(len(`,"templated":true`)); err != nil {
				return err
			}
		}
	}
	return nil
}
