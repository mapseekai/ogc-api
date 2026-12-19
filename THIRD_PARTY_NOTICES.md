# Third-party notices

The root [MIT License](LICENSE) covers the original work of this project. It does
not replace the copyright notices, licenses, or other terms applicable to
third-party materials. Preserve those notices when redistributing the materials.

## Bundled validation schemas and DTDs

The Go module includes 62 unmodified files under `testdata/schemas/` for
offline XML tests. The library does not load them at runtime. Keep this file,
the [source URLs and SHA-256 hashes](docs/schemas.lock.json), the original
headers and the [full notices](LICENSES/) together when redistributing them.
The counts below refer to the files checked on December 19, 2026. All matched
the upstream downloads byte for byte.

| Files | Attribution and redistribution terms |
| --- | --- |
| 53 OGC XSDs under `schemas.opengis.net/` (GML base, OWS, WMS and WMTS) | Copyright Open Geospatial Consortium, with dates in each file. Retain the source URLs, notices and status information. The [OGC Document Notice](LICENSES/OGC.txt) permits copying and distribution with attribution. This distribution makes no changes to the schemas. |
| 5 WMS DTDs under `schemas.opengis.net/wms/` | The original DTD files have no inline copyright. The [WMS copyright lists and notices](LICENSES/WMS.txt) accompany these copies. See the software terms below. |
| 2 SMIL XSDs under `schemas.opengis.net/gml/3.1.1/smil/` | Copyright 1998-2001 W3C (MIT, INRIA, Keio). All Rights Reserved. The files retain their original authorship, public URIs and upstream GML adaptation notes from 2002. Preserve those notes and the [W3C notices](LICENSES/W3C.txt). |
| 2 XSDs from `www.w3.org/` | The short notices below supply attribution for the two files without inline copyright. Include the [W3C notices](LICENSES/W3C.txt). |

### WMS DTDs

The [OGC Document Notice](https://www.ogc.org/about/policies/document-notice/)
directs DTDs to the [software terms](https://www.ogc.org/about/policies/software-licenses/).
The five files carry no individual license identifier. We include the
[historical OGC Software License 1.0](LICENSES/OGC.txt) and the copyright
lists and complete notices from the corresponding [WMS specifications](https://www.ogc.org/standards/wms/).
Those specifications allow unmodified redistribution with those lists and
notices. The license index alone does not establish an Apache 2.0 grant for
these files.

- WMS 1.0.0 capabilities, [00-028](https://docs.ogc.org/is/00-028/00-028.pdf). Copyright © 2000 Open Geospatial Consortium, Inc. All Rights Reserved.
- WMS 1.1.0 capabilities and exceptions, [01-047r2](https://docs.ogc.org/is/01-047r2/01-047r2.pdf). Copyright © 2001 Open Geospatial Consortium, Inc. All Rights Reserved.
- WMS 1.1.1 capabilities and exceptions, [01-068r3](https://docs.ogc.org/is/01-068r3/01-068r3.pdf). Copyright © 2002 Open Geospatial Consortium, Inc. All Rights Reserved.

These are deprecated implementation specifications. See the [OGC copyright notice and disclaimers](https://www.ogc.org/about/copyright-notice-and-disclaimers/).
Keep the contributor lists in `LICENSES/WMS.txt` with these short notices.
Check the relevant rights separately before distributing modified versions.

### W3C schemas

- [XLink schema](https://www.w3.org/1999/xlink.xsd). Copyright © 2008 World Wide Web Consortium (MIT, ERCIM, Keio, Beihang).
- [XML namespace schema](https://www.w3.org/2001/xml.xsd). Copyright © 2009 World Wide Web Consortium (MIT, ERCIM, Keio, Beihang).

The years follow the upstream Last-Modified dates. These works are distributed
under the [W3C Software and Document License](https://www.w3.org/Consortium/Legal/copyright-software)
in the hope that they will be useful, but WITHOUT ANY WARRANTY, without even
the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.
See also the [W3C Document License](https://www.w3.org/copyright/document-license-2015/)
and the [historical software terms](https://www.w3.org/copyright/software-license-2002/).

Copyright © 2015 W3C® (MIT, ERCIM, Keio, Beihang). This software or document
includes material copied from or derived from the [SMIL 2.0 schema](https://www.w3.org/2001/SMIL20/smil20.xsd)
and [SMIL 2.0 language schema](https://www.w3.org/2001/SMIL20/smil20-language.xsd).
The GML adaptations predate this project. No OGC or W3C endorsement or
certification is implied.

## Test fixtures and reference projects

- `server/testdata/*.xml` are golden responses produced by this project's tests
  (`server/engine_test.go`, including the `UPDATE_GOLDEN` workflow). Schema URLs
  in those responses identify external validation resources, not a transfer of
  ownership of those resources.
- `test/citefeatures/` provides project test code and synthetic in-memory data.
  Official ETS software and the separately maintained test executor are not
  bundled here; their own licenses apply when obtained and run separately.
- `examples/demo/fixture.png` is an original project-owned, generated 256×256
  geometric PNG under the root MIT license. The RC preparation replaced the older
  image whose provenance was not recorded. Its deterministic geometry generator and frozen-byte
  verification are in `examples/demo/demo_test.go` (`TestPNGFixture`). Regenerate
  from the repository root with Go 1.27.3:
  `UPDATE_DEMO_FIXTURE=1 GOTOOLCHAIN=go1.27.3 go test ./examples/demo -run TestPNGFixture`.
  The SHA-256 assertion pins the reviewed PNG; all supported Go versions verify
  the decoded pixels against the generator. No external imagery or map data is used.
- [docs/references.lock.json](docs/references.lock.json) records reference
  repositories and inspected license files. It identifies those inspections as
  reference-only or dependency API inspection, without copied source or fixtures;
  a reference entry does not relicense any upstream project.

## Dependencies and build tools

The root Go module uses the standard library and declares no external module
requirements. The separate `examples/fiber3` and `examples/gin` modules declare
framework and transitive dependencies in their own `go.mod` and `go.sum` files.
Those dependencies, the Go toolchain, and development/validation tools remain
under their respective licenses. They are not relicensed by this project's MIT
license. When distributing built examples or bundled tools, include the notices
required by the exact dependency versions and distribution contents.
