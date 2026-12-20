# WFS filter mapping and GeoJSON output

English · [简体中文](wfs-options.zh-CN.md) · [Documentation](README.md)

## Map public FES references

Set either callback in [`Config.XMLFilter`](../wfs/filter.go) to resolve references for a deployment. Both XML POST and GET with a FES `FILTER` use these callbacks. A nil callback uses the built-in name or ID mapping.

Each callback receives an `XMLReference` with the original collection ID, the XML-decoded reference, its trimmed local name, and its resolved namespace URI. A prefix declaration in the nearest XML scope takes precedence over a GET `NAMESPACES` binding. An unqualified reference has an empty namespace URI. For `ResourceId`, the text before the first colon is a prefix when a colon is present.

Return the original declared field name from `ValueReference`. The engine uses the declared type to validate the comparison. Return the selected collection's original ID and the stable feature ID from `ResourceID`. The engine validates both IDs and delivers each feature ID once, in first occurrence order. For the standalone KVP `RESOURCEID` parameter, send the generated WFS feature ID.

Declared field names in the application namespace and valid WFS feature IDs must keep their original meanings. The engine rejects unbound prefixes, conflicting aliases, invalid results, and callback errors with an `InvalidParameterValue` exception at `FILTER`. It keeps callback errors in the server-side cause. Callbacks can run concurrently and receive the request context. The host chooses the authorized catalog and Reader.

## Preserve the Reader's GeoJSON

Set [`Config.GeoJSON.PreserveFeatures`](../wfs/feature.go) and return a complete GeoJSON Feature in `Feature.GeoJSON` for each result. Continue to populate the existing ID, geometry, and properties fields. The Reader transfers ownership of the raw bytes with the page. Supply only public values in any extra members.

The raw Feature must have a string or number `id` that matches the Reader's ID. A numeric ID must use the exact number token as the Reader's string ID. Geometry and properties must match the Reader's values. Keys may appear in any order. The engine compares numbers by their exact token and strings by their decoded value. A null `properties` member is valid when the Reader supplies no properties. A `bbox` member must use the collection's coordinate dimensions.

The encoder retains the original ID type, numeric spelling, and public extra members. It compacts whitespace and applies JSON string escaping. The engine validates the entire page and emits an exception for an invalid result. `GeoJSON.MaxFeatureBytes` bounds each preserved feature, including input whitespace and output escaping. A zero value uses `MaxResponseBytes`, which also bounds the complete collection.

Set `Config.GeoJSON.OmitLinks` to omit the GeoJSON collection's pagination links. The engine generates counts and timestamps in both modes. Hits and zero-count requests return an empty `features` array. The zero-valued options use generated WFS feature IDs, encoded properties, and pagination links.
