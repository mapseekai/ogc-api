# Configure coordinate systems for Features

English · [简体中文](features-crs.zh-CN.md) · [Documentation](README.md)

Enable [Features Part 2](https://docs.ogc.org/is/18-058r1/18-058r1.html) for each collection that can transform coordinates. With `features.Options.CRS` unset, the collection retains Part 1 behavior. A WMS or Maps configuration cannot enable these parameters.

```go
package application

import (
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
)

func CoordinateOptions() features.Options {
	wgs84, _ := common.CRSByURI(common.CRS84)
	latitudeFirst, _ := common.CRSByURI("http://www.opengis.net/def/crs/EPSG/0/4326")
	mercator, _ := common.CRSByURI("http://www.opengis.net/def/crs/EPSG/0/3857")
	return features.Options{CRS: &features.CRSOptions{
		Supported:  []common.CRS{mercator, wgs84, latitudeFirst},
		DefaultCRS: common.CRS84, // Choose the default independently of the storage CRS.
	}}
}
```

Pass the result as `features.Service.Options`. The built-in lookup recognizes the exact URIs for CRS84, CRS84h, EPSG 4326, 4979, and 3857. For other systems, supply `common.CRS` with the URI, native axis order, dimensions, and geographic flag. A numeric SRID, URN, or HTTPS spelling does not alias an HTTP URI.

## Choose the coordinate system for each input

| Parameter | Reader field | Default |
| --- | --- | --- |
| `bbox-crs` | `Query.BBoxCRS` | CRS84 for four numbers, CRS84h for six |
| `crs` | `Query.OutputCRS` | CRS84 unless the collection selects CRS84h |
| `filter-crs` | `Filter.CRSDefinition` and geometry nodes | CRS84 or CRS84h by literal dimension |

For example, these values select a box around Paris in latitude-first EPSG:4326. The Reader must return projected coordinates in meters. Use a collection configured as above.

```sh
curl -G 'http://localhost:8080/ogc/collections/roads/items' \
  --data-urlencode 'bbox=48.8,2.2,48.9,2.4' \
  --data-urlencode 'bbox-crs=http://www.opengis.net/def/crs/EPSG/0/4326' \
  --data-urlencode 'crs=http://www.opengis.net/def/crs/EPSG/0/3857'
```

Supply `bbox` with `bbox-crs`. Match the dimension of the selected CRS. Each corner uses native axes. Only a geographic longitude axis can wrap across the antimeridian. Check projected coordinates against the projection's valid area in the backend. Never infer a missing height of zero.

## Return the actual CRS

1. Transform every geometry and its bounding box before you return the result.
2. Set `Page.CRS` for a list and `Feature.CRS` for a single item. Any per-item CRS in a page must match the page.
3. Check `Content-Crs` on successful item and collection reads, including HEAD. A missing or inconsistent acknowledgement indicates a provider error.

Declare only supported systems in the collection. If you publish `storageCrs`, include it in the supported list. Supply the coordinate epoch when applicable. Storage metadata never changes the output default.

## Verify coordinate handling

| Requirement | Evidence |
| --- | --- |
| URI, dimensions, axis order, bbox validation | [CRS tests](../common/crs_test.go) |
| Collection list, storage system, epoch, defaults | [Snapshot tests](../api/catalog_test.go) |
| Query parsing and unsupported systems | [Features tests](../features/crs_test.go) |
| Reader acknowledgements and response headers | [Engine tests](../api/features_test.go) |

```sh
go test -race ./common ./features ./cql2 ./api ./test/citefeatures
./scripts/check.sh --consumers
go test -run='^$' -fuzz='^FuzzCRSQuery$' -fuzztime=5s -parallel=2 ./features
go test -run='^$' -bench=BenchmarkCRS -benchmem ./features
```

Use known points to test the actual coordinate transform. For the official executable test suite, prepare the JAR and deployment described in [CITE setup](cite.md).

```sh
python3 test/citefeatures/run_ets.py --jar PATH_TO_OFFICIAL_1.9_AIO \
  --iut http://127.0.0.1:18090/ --output .artifacts/cite-features-2d
python3 test/citefeatures/run_ets.py --jar PATH_TO_OFFICIAL_1.9_AIO \
  --iut http://127.0.0.1:18090/three-dimensional/ --output .artifacts/cite-features-3d
```

See the [release evidence](release-v0.1.0-rc.1.md) for the differences between the 2D and 3D runs.
