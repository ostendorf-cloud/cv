# Changelog

## [v0.4.0](https://github.com/ostendorf-cloud/cv/compare/v0.3.0...v0.4.0) (2027-01-01)

### Features

- **pdf:** print the CV in the accepted two page layout ([#28](https://github.com/ostendorf-cloud/cv/pull/28))

## [v0.3.0](https://github.com/ostendorf-cloud/cv/compare/v0.2.1...v0.3.0) (2026-12-31)

### Features

- **api:** serve localized technologies and verified logos through cvd ([#25](https://github.com/ostendorf-cloud/cv/pull/25))

## [v0.2.1](https://github.com/ostendorf-cloud/cv/compare/v0.2.0...v0.2.1) (2026-12-30)

### Bug Fixes

- **data:** list Calbridge and Solobill as active and define the states ([#24](https://github.com/ostendorf-cloud/cv/pull/24))
- **cv:** resolve four consumer regressions ([#22](https://github.com/ostendorf-cloud/cv/pull/22))

## [v0.2.0](https://github.com/ostendorf-cloud/cv/compare/v0.1.0...v0.2.0) (2026-12-28)

### Breaking Changes

- **api:** serve projects, CV and PDF to token-authenticated readers ([#18](https://github.com/ostendorf-cloud/cv/pull/18))
- **chart:** fail on an HTTPRoute without parent refs ([#15](https://github.com/ostendorf-cloud/cv/pull/15))

### Features

- **cv:** name and link every project, add skill levels to the PDF ([#16](https://github.com/ostendorf-cloud/cv/pull/16))
- **cv:** add the projects of ostendorf.dev to the CV data ([#10](https://github.com/ostendorf-cloud/cv/pull/10))

### Bug Fixes

- stop when the image lookup or the signature check is unclear ([#14](https://github.com/ostendorf-cloud/cv/pull/14))
- **cv:** drop solobill as evidence of skills until it is built ([#13](https://github.com/ostendorf-cloud/cv/pull/13))
- **cv:** write the German CV texts again from the facts ([#12](https://github.com/ostendorf-cloud/cv/pull/12))

## v0.1.0 (2026-12-20)

### Features

- **cv:** render the PDF and serve it from cvd ([#4](https://github.com/ostendorf-cloud/cv/pull/4))
- **cvd:** enrich projects with GitHub data ([#6](https://github.com/ostendorf-cloud/cv/pull/6))
- **cv:** render the GitHub profile README block ([#5](https://github.com/ostendorf-cloud/cv/pull/5))
- add name, summary, links and state to projects ([#3](https://github.com/ostendorf-cloud/cv/pull/3))
- rebuild cv and cvd on the current rules ([#1](https://github.com/ostendorf-cloud/cv/pull/1))
