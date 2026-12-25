# Non-Blackbox Tests (White-Box / Internal Package Tests)

In Go, tests declared with `package <pkg>` (rather than `package <pkg>_test`) are non-blackbox (white-box) tests. They are compiled as part of the package under test to access unexported internal symbols (private functions, types, fields, or internal helpers).

All 72 tests that exclusively use exported APIs have been successfully converted to blackbox tests (`package <pkg>_test`). The remaining 19 test files listed below cannot be converted to blackbox tests without modifying production code or resolving name collisions.

## Overview

- **Remaining non-blackbox test files:** 19
- **Total test functions:** 97

### Breakdown by Module

| Module | Non-Blackbox Files | Test Functions |
| :--- | :--- | :--- |
| `bqz` | 1 | 2 |
| `commonz` | 9 | 72 |
| `cryptz` | 9 | 23 |
| **Total** | **19** | **97** |

---

## Module: `bqz` (1 files, 2 tests)

### `bqz/bqzschema/bqzschema_unit_test.go`
- **Package:** `package bqzschema`
- **Why it cannot be blackbox without code changes:** Calls unexported package function `fix(s bigquery.Schema)`.
- **Tests (2):**
  - `TestUnitNativeTableJSON`
  - `TestUnitFixDoesNotMutateInput`

## Module: `commonz` (9 files, 72 tests)

### `commonz/constraintz/optionalz/optionalz_unit_test.go`
- **Package:** `package optionalz`
- **Why it cannot be blackbox without code changes:** Directly accesses unexported struct fields `value` and `present` on `Optional[T]`.
- **Tests (6):**
  - `TestUnitNew`
  - `TestUnitPresent`
  - `TestUnitEmpty`
  - `TestUnitIsPresent`
  - `TestUnitGet`
  - `TestUnitMust`

### `commonz/hivepartz/hivepartz_unit_test.go`
- **Package:** `package hivepartz`
- **Why it cannot be blackbox without code changes:** Directly accesses unexported struct field `names` on `HiveParts`.
- **Tests (11):**
  - `TestUnitHivePartsAddGetOptionalNames`
  - `TestUnitHivePartsFormatString`
  - `TestUnitHivePartsFormatStringAndString`
  - `TestUnitHivePartsFormat`
  - `TestUnitParseString`
  - `TestUnitParse`
  - `TestUnitMustParse`
  - `TestUnitHivePartsGobEncoding`
  - `TestUnitHivePartsJsonEncoding`
  - `TestUnitNew`
  - `TestUnitFrom`

### `commonz/httpexecz/httpexecz_unit_test.go`
- **Package:** `package httpexecz`
- **Why it cannot be blackbox without code changes:** Calls unexported method `buildArgs()` on `Transport` and unexported function `normalizeHTTP2StatusLine()`.
- **Tests (11):**
  - `TestUnitHttpexeczBuildArgs`
  - `TestUnitHttpexeczMethods`
  - `TestUnitHttpexeczStatusCodes`
  - `TestUnitHttpexeczRedirects`
  - `TestUnitHttpexeczEarlyClose`
  - `TestUnitHttpexeczTimeoutAndCancel`
  - `TestUnitHttpexeczDiskStrategyAndDumpDir`
  - `TestUnitHttpexeczNewClient`
  - `TestUnitHttpexeczBeforeExec`
  - `TestUnitHttpexeczHTTP2StatusLine`
  - `TestUnitHttpexeczErrors`

### `commonz/logz/logzhttp/logzhttp_unit_test.go`
- **Package:** `package logzhttp`
- **Why it cannot be blackbox without code changes:** Instantiates and uses unexported test logger type `tlogger`.
- **Tests (5):**
  - `TestUnitLogzhttpConstructors`
  - `TestUnitLogzhttpRoundTrip`
  - `TestUnitLogzhttpErrors`
  - `TestUnitLogzhttpTracing`
  - `TestUnitLogzhttpGlobalReplacement`

### `commonz/logz/logzprovider/logzproviderstructured/logzproviderstructured_unit_test.go`
- **Package:** `package logzproviderstructured`
- **Why it cannot be blackbox without code changes:** Calls unexported function `parseSeverity()`.
- **Tests (6):**
  - `TestUnitParseSeverity`
  - `TestUnitParseSourceLocation`
  - `TestUnitConvertTimestamp`
  - `TestUnitGetTraceId`
  - `TestUnitGetTraceFullId`
  - `TestUnitPost`

### `commonz/pathz/patternpathz/patternpathz_unit_test.go`
- **Package:** `package patternpathz`
- **Why it cannot be blackbox without code changes:** Directly accesses unexported struct fields `segments` and `names` on `PatternPath`.
- **Tests (5):**
  - `TestUnitParse`
  - `TestUnitFormat`
  - `TestUnitMustFormat`
  - `TestUnitParsePath`
  - `TestUnitMustParse`

### `commonz/regexpz/regexpz_collection_unit_test.go`
- **Package:** `package regexpz`
- **Why it cannot be blackbox without code changes:** Directly accesses unexported struct field `coll` on `RegexpCollection`.
- **Tests (5):**
  - `TestUnitCollectionNew`
  - `TestUnitCollectionGet`
  - `TestUnitCollectionMust`
  - `TestUnitPackageLevelGet`
  - `TestUnitPackageLevelMust`

### `commonz/staticz/staticzwriter/staticzwriter_unit_test.go`
- **Package:** `package staticzwriter`
- **Why it cannot be blackbox without code changes:** Instantiates and tests unexported line encoder type `lineEncoder`.
- **Tests (4):**
  - `TestUnitLineEncoder`
  - `TestUnitCreateTarGz`
  - `TestUnitGenerate`
  - `TestUnitGenerateDeterministic`

### `commonz/validation/checker/checker_unit_test.go`
- **Package:** `package checker`
- **Why it cannot be blackbox without code changes:** Defines `func TestUnitFail`, which collides with `TestUnitFail` in `checker_api_unit_test.go` when both reside in `package checker_test`.
- **Tests (19):**
  - `TestUnitTrue`
  - `TestUnitFalse`
  - `TestUnitEqual`
  - `TestUnitNotEqual`
  - `TestUnitOneOf`
  - `TestUnitFail`
  - `TestUnitNotNil`
  - `TestUnitGreater`
  - `TestUnitGreaterOrEqual`
  - `TestUnitLess`
  - `TestUnitLessOrEqual`
  - `TestUnitEmpty`
  - `TestUnitNotEmpty`
  - `TestUnitLen`
  - `TestUnitStrPrefix`
  - `TestUnitStrEmpty`
  - `TestUnitStrNotEmpty`
  - `TestUnitStrContains`
  - `TestUnitStrNotContains`

## Module: `cryptz` (9 files, 23 tests)

### `cryptz/cmdcryptz/cmd25519_unit_test.go`
- **Package:** `package cmdcryptz`
- **Why it cannot be blackbox without code changes:** Calls unexported command constructor functions `new25519PubCmd()` and `new25519IdCmd()`.
- **Tests (1):**
  - `TestUnit25519Command`

### `cryptz/cmdcryptz/cmdjwt_unit_test.go`
- **Package:** `package cmdcryptz`
- **Why it cannot be blackbox without code changes:** Calls unexported command constructor functions `newJwtSealCmd()` and `newJwtInspectCmd()`.
- **Tests (1):**
  - `TestUnitJwtCommand`

### `cryptz/cmdcryptz/cmdjwtmsg_unit_test.go`
- **Package:** `package cmdcryptz`
- **Why it cannot be blackbox without code changes:** Calls unexported helper function `saveKeyRingFile()` and command constructor `newJwtMsgEncryptCmd()`.
- **Tests (1):**
  - `TestUnitJwtMsgCommand`

### `cryptz/cmdcryptz/cmdjwtstate_unit_test.go`
- **Package:** `package cmdcryptz`
- **Why it cannot be blackbox without code changes:** Calls unexported command constructor functions `newJwtStateEncryptCmd()` and `newJwtStateDecryptCmd()`.
- **Tests (1):**
  - `TestUnitJwtStateCommand`

### `cryptz/cmdcryptz/cmdkeyring_unit_test.go`
- **Package:** `package cmdcryptz`
- **Why it cannot be blackbox without code changes:** Calls unexported command constructor functions `newKeyringInitCmd()` and `newKeyringListCmd()`.
- **Tests (1):**
  - `TestUnitKeyringCommand`

### `cryptz/cmdcryptz/cmdkraes_unit_test.go`
- **Package:** `package cmdcryptz`
- **Why it cannot be blackbox without code changes:** Calls unexported command constructor functions `newKrAesInitCmd()` and `newKrAesListCmd()`.
- **Tests (1):**
  - `TestUnitKrAesCommand`

### `cryptz/cmdcryptz/cmdrand_unit_test.go`
- **Package:** `package cmdcryptz`
- **Why it cannot be blackbox without code changes:** Calls unexported command constructor function `newRandCmd()`.
- **Tests (1):**
  - `TestUnitRandCommand`

### `cryptz/cmdcryptz/cmdrsa_unit_test.go`
- **Package:** `package cmdcryptz`
- **Why it cannot be blackbox without code changes:** Calls unexported command constructor functions `newRsaPubCmd()` and `newRsaIdCmd()`.
- **Tests (1):**
  - `TestUnitRsaCommand`

### `cryptz/cryptzrsa/cryptzrsakeyring/cryptzrsakeyring_unit_test.go`
- **Package:** `package cryptzrsakeyring`
- **Why it cannot be blackbox without code changes:** Directly accesses unexported struct field `owners` on `KeyRing`.
- **Tests (15):**
  - `TestUnitGenerate`
  - `TestUnitAddPublic`
  - `TestUnitAddPublicDuplicateKey`
  - `TestUnitAddPublicInvalidOwnerName`
  - `TestUnitAddPrivate`
  - `TestUnitCurrent`
  - `TestUnitCurrentNoOwner`
  - `TestUnitKeyId`
  - `TestUnitKeyIdNotFound`
  - `TestUnitOwners`
  - `TestUnitOwnersNoKeysFound`
  - `TestUnitGetOwnerNamesEmpty`
  - `TestUnitExportImport`
  - `TestUnitDeleteKey`
  - `TestUnitDeletePrivate`

