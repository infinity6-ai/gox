# Non-Blackbox Tests (White-Box / Internal Package Tests)

In Go, tests declared with `package <pkg>` (rather than `package <pkg>_test`) are non-blackbox (white-box) tests. They are compiled as part of the package under test and have access to unexported functions, types, and variables.

## Overview

- **Total non-blackbox test files:** 91
- **Total test functions:** 314

### Breakdown by Module

| Module | Test Files | Test Functions |
| :--- | :--- | :--- |
| `_build` | 5 | 18 |
| `bqz` | 1 | 2 |
| `commonz` | 28 | 143 |
| `cryptz` | 10 | 25 |
| `flowz` | 45 | 123 |
| `schemaz` | 2 | 3 |
| **Total** | **91** | **314** |

---

## Module: `_build` (5 files, 18 tests)

### `_build/internal/builder/builder_unit_test.go`
- **Package:** `package builder`
- **Tests (5):**
  - `TestUnitBuilderRegistration`
  - `TestUnitBuilderComponentPipes`
  - `TestUnitBuilderDAGDependencies`
  - `TestUnitBuilderRemoteTestIsolation`
  - `TestUnitBuilderCobraMount`

### `_build/internal/comps/comps_unit_test.go`
- **Package:** `package comps`
- **Tests (5):**
  - `TestUnitCompsRegistry`
  - `TestUnitCompsHasTestScript`
  - `TestUnitCompsValidateGraph`
  - `TestUnitCompsValidateDirs`
  - `TestUnitCompsMustValidate`

### `_build/internal/tasks/tasks_unit_test.go`
- **Package:** `package tasks`
- **Tests (4):**
  - `TestMain`
  - `TestUnitTasksFastRuns`
  - `TestUnitTasksFailurePanics`
  - `TestUnitTasksGitOperations`

### `_build/internal/tasks/tasks_work_unit_test.go`
- **Package:** `package tasks`
- **Tests (2):**
  - `TestUnitTasksWorkInit`
  - `TestUnitTasksWorkInitExternalValidation`

### `_build/internal/versioninc/versioninc_unit_test.go`
- **Package:** `package versioninc`
- **Tests (2):**
  - `TestUnitVersionincNext`
  - `TestUnitVersionincIncrementFile`

## Module: `bqz` (1 files, 2 tests)

### `bqz/bqzschema/bqzschema_unit_test.go`
- **Package:** `package bqzschema`
- **Tests (2):**
  - `TestUnitNativeTableJSON`
  - `TestUnitFixDoesNotMutateInput`

## Module: `commonz` (28 files, 143 tests)

### `commonz/constraintz/optionalz/optionalz_unit_test.go`
- **Package:** `package optionalz`
- **Tests (6):**
  - `TestUnitNew`
  - `TestUnitPresent`
  - `TestUnitEmpty`
  - `TestUnitIsPresent`
  - `TestUnitGet`
  - `TestUnitMust`

### `commonz/csvz/csvz_parser_unit_test.go`
- **Package:** `package csvz`
- **Tests (6):**
  - `TestUnitCsvzStreamingParse`
  - `TestUnitCsvzParseInto`
  - `TestUnitCsvzRecordMarshalerUnmarshaler`
  - `TestUnitCsvzCustomHeaders`
  - `TestUnitCsvzStreamingFormat`
  - `TestUnitCsvzMust`

### `commonz/gobz/gobz_clone_unit_test.go`
- **Package:** `package gobz`
- **Tests (2):**
  - `TestUnitCopy`
  - `TestUnitClone`

### `commonz/gobz/gobz_must_unit_test.go`
- **Package:** `package gobz`
- **Tests (6):**
  - `TestUnitGobzMustFormat`
  - `TestUnitGobzMustParse`
  - `TestUnitGobzMustParseReader`
  - `TestUnitGobzMustFormatWriter`
  - `TestUnitGobzMustCopy`
  - `TestUnitGobzMustClone`

### `commonz/gobz/gobz_parser_unit_test.go`
- **Package:** `package gobz`
- **Tests (3):**
  - `TestUnitParseReaderAndFormatWriter`
  - `TestUnitParse`
  - `TestUnitParseReader`

### `commonz/hivepartz/hivepartz_unit_test.go`
- **Package:** `package hivepartz`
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

### `commonz/jsonz/jsonz_clone_unit_test.go`
- **Package:** `package jsonz`
- **Tests (2):**
  - `TestUnitCopy`
  - `TestUnitClone`

### `commonz/jsonz/jsonz_line_unit_test.go`
- **Package:** `package jsonz`
- **Tests (9):**
  - `TestUnitLineParseReader`
  - `TestUnitLineParseStream`
  - `TestUnitLineParseInto`
  - `TestUnitLineFormatWriter`
  - `TestUnitLineFormatReadCloser`
  - `TestUnitLineFormatReader`
  - `TestUnitLineFormatAndBytes`
  - `TestUnitLineFormatStream`
  - `TestUnitLineFormatReaderStream`

### `commonz/jsonz/jsonz_must_unit_test.go`
- **Package:** `package jsonz`
- **Tests (7):**
  - `TestUnitJsonzMustParseReader`
  - `TestUnitJsonzMustParse`
  - `TestUnitJsonzMustFormatWriter`
  - `TestUnitJsonzMustFormatReader`
  - `TestUnitJsonzMustFormat`
  - `TestUnitJsonzMustCopy`
  - `TestUnitJsonzMustClone`

### `commonz/jsonz/jsonz_parser_unit_test.go`
- **Package:** `package jsonz`
- **Tests (9):**
  - `TestUnitParseReader`
  - `TestUnitParse`
  - `TestUnitFormatWriter`
  - `TestUnitFormatReadCloser`
  - `TestUnitFormat`
  - `TestUnitParseReaderUntilEOF`
  - `TestUnitParseInto`
  - `TestUnitFormatReader`
  - `TestUnitFormatBytes`

### `commonz/jsonz/jsonzembedded/jsonzembedded_unit_test.go`
- **Package:** `package jsonzembedded`
- **Tests (3):**
  - `TestUnitEmbeddedMarshal`
  - `TestUnitEmbeddedUnmarshal`
  - `TestUnitEmbeddedDirectFieldAccess`

### `commonz/logz/logzhttp/logzhttp_unit_test.go`
- **Package:** `package logzhttp`
- **Tests (5):**
  - `TestUnitLogzhttpConstructors`
  - `TestUnitLogzhttpRoundTrip`
  - `TestUnitLogzhttpErrors`
  - `TestUnitLogzhttpTracing`
  - `TestUnitLogzhttpGlobalReplacement`

### `commonz/logz/logzprovider/logzproviderstructured/logzproviderstructured_unit_test.go`
- **Package:** `package logzproviderstructured`
- **Tests (6):**
  - `TestUnitParseSeverity`
  - `TestUnitParseSourceLocation`
  - `TestUnitConvertTimestamp`
  - `TestUnitGetTraceId`
  - `TestUnitGetTraceFullId`
  - `TestUnitPost`

### `commonz/pathz/pathz_getter_unit_test.go`
- **Package:** `package pathz`
- **Tests (2):**
  - `TestUnitPathGetters`
  - `TestUnitParentMethod`

### `commonz/pathz/pathz_gob_unit_test.go`
- **Package:** `package pathz`
- **Tests (2):**
  - `TestUnitPathGobEncodingRoundtrip`
  - `TestUnitPathGobEncodingInvalid`

### `commonz/pathz/pathz_isbaseof_unit_test.go`
- **Package:** `package pathz`
- **Tests (1):**
  - `TestUnitIsBaseOf`

### `commonz/pathz/pathz_join_unit_test.go`
- **Package:** `package pathz`
- **Tests (2):**
  - `TestUnitPathJoin`
  - `TestUnitPathJoinNames`

### `commonz/pathz/pathz_json_unit_test.go`
- **Package:** `package pathz`
- **Tests (1):**
  - `TestUnitPathJson`

### `commonz/pathz/pathz_relative_unit_test.go`
- **Package:** `package pathz`
- **Tests (1):**
  - `TestUnitExtractRelative`

### `commonz/pathz/patternpathz/patternpathz_unit_test.go`
- **Package:** `package patternpathz`
- **Tests (5):**
  - `TestUnitParse`
  - `TestUnitFormat`
  - `TestUnitMustFormat`
  - `TestUnitParsePath`
  - `TestUnitMustParse`

### `commonz/regexpz/regexpz_collection_unit_test.go`
- **Package:** `package regexpz`
- **Tests (5):**
  - `TestUnitCollectionNew`
  - `TestUnitCollectionGet`
  - `TestUnitCollectionMust`
  - `TestUnitPackageLevelGet`
  - `TestUnitPackageLevelMust`

### `commonz/slicez/slicez_unit_test.go`
- **Package:** `package slicez`
- **Tests (11):**
  - `TestUnitSetLen`
  - `TestUnitGrowLenTo`
  - `TestUnitGrowLenBy`
  - `TestUnitUpdate`
  - `TestUnitMustUpdate`
  - `TestUnitMap`
  - `TestUnitMustMap`
  - `TestUnitFilter`
  - `TestUnitMustFilter`
  - `TestUnitUnique`
  - `TestUnitUniqueC`

### `commonz/staticz/staticzwriter/staticzwriter_unit_test.go`
- **Package:** `package staticzwriter`
- **Tests (4):**
  - `TestUnitLineEncoder`
  - `TestUnitCreateTarGz`
  - `TestUnitGenerate`
  - `TestUnitGenerateDeterministic`

### `commonz/validation/checker/checker_unit_test.go`
- **Package:** `package checker`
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

### `commonz/validation/validation_comprable_unit_test.go`
- **Package:** `package validation`
- **Tests (1):**
  - `TestUnitValidationComparable`

### `commonz/validation/validation_fail_unit_test.go`
- **Package:** `package validation`
- **Tests (2):**
  - `TestUnitValidationError`
  - `TestUnitValidationFail`

### `commonz/validation/validation_ordered_unit_test.go`
- **Package:** `package validation`
- **Tests (1):**
  - `TestUnitValidationOrdered`

## Module: `cryptz` (10 files, 25 tests)

### `cryptz/cmdcryptz/cmd25519_unit_test.go`
- **Package:** `package cmdcryptz`
- **Tests (1):**
  - `TestUnit25519Command`

### `cryptz/cmdcryptz/cmdjwt_unit_test.go`
- **Package:** `package cmdcryptz`
- **Tests (1):**
  - `TestUnitJwtCommand`

### `cryptz/cmdcryptz/cmdjwtmsg_unit_test.go`
- **Package:** `package cmdcryptz`
- **Tests (1):**
  - `TestUnitJwtMsgCommand`

### `cryptz/cmdcryptz/cmdjwtstate_unit_test.go`
- **Package:** `package cmdcryptz`
- **Tests (1):**
  - `TestUnitJwtStateCommand`

### `cryptz/cmdcryptz/cmdkeyring_unit_test.go`
- **Package:** `package cmdcryptz`
- **Tests (1):**
  - `TestUnitKeyringCommand`

### `cryptz/cmdcryptz/cmdkraes_unit_test.go`
- **Package:** `package cmdcryptz`
- **Tests (1):**
  - `TestUnitKrAesCommand`

### `cryptz/cmdcryptz/cmdrand_unit_test.go`
- **Package:** `package cmdcryptz`
- **Tests (1):**
  - `TestUnitRandCommand`

### `cryptz/cmdcryptz/cmdrsa_unit_test.go`
- **Package:** `package cmdcryptz`
- **Tests (1):**
  - `TestUnitRsaCommand`

### `cryptz/cryptz25519/cryptz25519_unit_test.go`
- **Package:** `package cryptz25519`
- **Tests (2):**
  - `TestUnitExtractPubKey`
  - `TestUnitDeriveFromRSA`

### `cryptz/cryptzrsa/cryptzrsakeyring/cryptzrsakeyring_unit_test.go`
- **Package:** `package cryptzrsakeyring`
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

## Module: `flowz` (45 files, 123 tests)

### `flowz/adapter/chanflowz/chanflowz_unit_test.go`
- **Package:** `package chanflowz`
- **Tests (4):**
  - `TestUnitChanPipeFromChan`
  - `TestUnitChanPipeFromChanReadiness`
  - `TestUnitChanPipeFromChanCancellation`
  - `TestUnitChanPipeConcurrentProducer`

### `flowz/adapter/sliceflowz/sliceflowz_unit_test.go`
- **Package:** `package sliceflowz`
- **Tests (2):**
  - `TestUnitSlicePipeNewSplit`
  - `TestUnitSlicePipeNewPipe`

### `flowz/cluster/cluster_unit_test.go`
- **Package:** `package cluster`
- **Tests (3):**
  - `TestUnitClusterFraming`
  - `TestUnitClusterStreamingHTTP2`
  - `TestUnitClusterErrors`

### `flowz/control/control_unit_test.go`
- **Package:** `package control`
- **Tests (3):**
  - `TestUnitControlMultiplicativeDecrease`
  - `TestUnitControlAdditiveIncrease`
  - `TestUnitControlBufferBudgeting`

### `flowz/dynchan/dynchan_unit_test.go`
- **Package:** `package dynchan`
- **Tests (7):**
  - `TestUnitDynChanFIFOAndDrain`
  - `TestUnitDynChanBackpressure`
  - `TestUnitDynChanOversizedItem`
  - `TestUnitDynChanSetLimit`
  - `TestUnitDynChanContextCancellation`
  - `TestUnitDynChanPopBatch`
  - `TestUnitDynChanConcurrentStress`

### `flowz/element/element_unit_test.go`
- **Package:** `package element`
- **Tests (2):**
  - `TestUnitElementCodecs`
  - `TestUnitElementSizeOf`

### `flowz/flowz/flowz_buffer_unit_test.go`
- **Package:** `package flowz`
- **Tests (5):**
  - `TestUnitPipeBufferAndReadiness`
  - `TestUnitProduce`
  - `TestUnitPipeNames`
  - `TestUnitPipeWriterSetTotalElements`
  - `TestUnitPipeWriterSetWork`

### `flowz/flowz/flowz_concurrency_unit_test.go`
- **Package:** `package flowz`
- **Tests (1):**
  - `TestUnitConcurrency`

### `flowz/flowz/flowz_fetcher_unit_test.go`
- **Package:** `package flowz`
- **Tests (6):**
  - `TestUnitMemoryFetcher`
  - `TestUnitMemoryFetcherZeroValue`
  - `TestUnitMemoryFetcherPeekDiscard`
  - `TestUnitMemoryFetcherByteSize`
  - `TestUnitMemoryFetcherNilFetchFnPanic`
  - `TestUnitMemoryFetcherReadMaxExceedsLenPanic`

### `flowz/flowz/flowz_split_unit_test.go`
- **Package:** `package flowz`
- **Tests (3):**
  - `TestUnitSliceSplit`
  - `TestUnitSliceSplitPeekDiscard`
  - `TestUnitSliceSplitReadMaxExceedsLenPanic`

### `flowz/flowz/flowz_unit_test.go`
- **Package:** `package flowz`
- **Tests (2):**
  - `TestUnitPartialHandledError`
  - `TestUnitPipeAndSplitInfo`

### `flowz/flowzfetch/flowz_fetch_unit_test.go`
- **Package:** `package flowzfetch`
- **Tests (7):**
  - `TestUnitDiscard`
  - `TestUnitDiscardFully`
  - `TestUnitDiscardUntilFully`
  - `TestUnitReadMax`
  - `TestUnitReadFully`
  - `TestUnitReadUntilFully`
  - `TestUnitParsePartialHandledCount`

### `flowz/flowzio/flowziocsv/flowziocsv_unit_test.go`
- **Package:** `package flowziocsv`
- **Tests (4):**
  - `TestUnitCsvRoundTrip`
  - `TestUnitCsvErrStop`
  - `TestUnitCsvContextCancellation`
  - `TestUnitNewCoder`

### `flowz/flowztk/flowztkbroadcast/flowztkbroadcast_broadcast_unit_test.go`
- **Package:** `package flowztkbroadcast`
- **Tests (1):**
  - `TestUnitBroadcast`

### `flowz/flowztk/flowztkbuffer/flowztkbuffer_buffer_unit_test.go`
- **Package:** `package flowztkbuffer`
- **Tests (1):**
  - `TestUnitBufferTransform`

### `flowz/flowztk/flowztkchan/flowztkchan_tochan_unit_test.go`
- **Package:** `package flowztkchan`
- **Tests (3):**
  - `TestUnitToChanTask`
  - `TestUnitToChanLifecycle`
  - `TestUnitToChanSchedulerIntegration`

### `flowz/flowztk/flowztkcloudrun/flowztkcloudrun_task_unit_test.go`
- **Package:** `package flowztkcloudrun`
- **Tests (1):**
  - `TestUnitCloudRunAlias`

### `flowz/flowztk/flowztkcluster/flowztkcluster_task_unit_test.go`
- **Package:** `package flowztkcluster`
- **Tests (1):**
  - `TestUnitFlowztkCluster`

### `flowz/flowztk/flowztkcollect/flowztkcollect_collector_unit_test.go`
- **Package:** `package flowztkcollect`
- **Tests (3):**
  - `TestUnitCollector`
  - `TestUnitCollectorLifecycle`
  - `TestUnitCollectorConcurrent`

### `flowz/flowztk/flowztkfilter/flowztkfilter_filter_unit_test.go`
- **Package:** `package flowztkfilter`
- **Tests (3):**
  - `TestUnitFilterTransform`
  - `TestUnitFilterSplit`
  - `TestUnitFilterSplitPeekDiscard`

### `flowz/flowztk/flowztkflatmap/flowztkflatmap_flatmap_unit_test.go`
- **Package:** `package flowztkflatmap`
- **Tests (3):**
  - `TestUnitFlatMapTransform`
  - `TestUnitFlatMapSplit`
  - `TestUnitFlatMapSplitPeekDiscard`

### `flowz/flowztk/flowztkio/flowztkio_lines_unit_test.go`
- **Package:** `package flowztkio`
- **Tests (1):**
  - `TestUnitLineScanner`

### `flowz/flowztk/flowztkkey/flowztkkey_reduce_unit_test.go`
- **Package:** `package flowztkkey`
- **Tests (1):**
  - `TestUnitKey`

### `flowz/flowztk/flowztkmap/flowztkmap_map_unit_test.go`
- **Package:** `package flowztkmap`
- **Tests (3):**
  - `TestUnitMapTransform`
  - `TestUnitMapSplit`
  - `TestUnitMapSplitPeekDiscard`

### `flowz/flowztk/flowztkmerge/flowztkmerge_merge_unit_test.go`
- **Package:** `package flowztkmerge`
- **Tests (2):**
  - `TestUnitMergeEdgeCases`
  - `TestUnitMergeMultiBranch`

### `flowz/flowztk/flowztksort/flowztksort_topn_unit_test.go`
- **Package:** `package flowztksort`
- **Tests (1):**
  - `TestUnitTopN`

### `flowz/flowztk/flowztktap/flowztktap_tap_unit_test.go`
- **Package:** `package flowztktap`
- **Tests (3):**
  - `TestUnitTapTransform`
  - `TestUnitTapSplit`
  - `TestUnitTapSplitPeekDiscard`

### `flowz/flowztk/flowztktransform/flowztktransform_transform_unit_test.go`
- **Package:** `package flowztktransform`
- **Tests (3):**
  - `TestUnitTransformV2`
  - `TestUnitTransformV2EndSplit`
  - `TestUnitTransformV2PipeAndSplitConfig`

### `flowz/internal/clusterframe/clusterframe_unit_test.go`
- **Package:** `package clusterframe`
- **Tests (1):**
  - `TestUnitClusterFrame`

### `flowz/internal/mockstate/mockstate_unit_test.go`
- **Package:** `package mockstate`
- **Tests (1):**
  - `TestUnitMockState`

### `flowz/internal/mustenvelop/mustenvelop_unit_test.go`
- **Package:** `package mustenvelop`
- **Tests (2):**
  - `TestUnitEnvelopedError`
  - `TestUnitEnvelopAndErrorf`

### `flowz/internal/sample/gauges/gauges_unit_test.go`
- **Package:** `package gauges`
- **Tests (1):**
  - `TestUnitGaugesPipeline`

### `flowz/internal/sample/gauges/main/main_unit_test.go`
- **Package:** `package main`
- **Tests (1):**
  - `TestUnitMainGaugesCLI`

### `flowz/internal/sample/wordcount/main/main_unit_test.go`
- **Package:** `package main`
- **Tests (2):**
  - `TestUnitMainWordCountStdin`
  - `TestUnitMainWordCountFile`

### `flowz/internal/sample/wordcount/wordcount_unit_test.go`
- **Package:** `package wordcount`
- **Tests (5):**
  - `TestUnitWordCountBasic`
  - `TestUnitWordCountSerialization`
  - `TestUnitWordCountRunStream`
  - `TestUnitWordCountLargeStreamDeadlockPrevention`
  - `TestUnitWordCountPrint`

### `flowz/metric/metric_unit_test.go`
- **Package:** `package metric`
- **Tests (4):**
  - `TestUnitMetricSnapshot`
  - `TestUnitMetricConcurrentUpdates`
  - `TestUnitPipelineSnapshot`
  - `TestUnitWorkProgress`

### `flowz/monitor/monitorconsole/monitorconsole_unit_test.go`
- **Package:** `package monitorconsole`
- **Tests (5):**
  - `TestUnitMonitorConsoleRender`
  - `TestUnitMonitorConsoleRetry`
  - `TestUnitMonitorConsoleOnTickInPlace`
  - `TestUnitMonitorConsoleIsTerminal`
  - `TestUnitMonitorConsoleTaskPipes`

### `flowz/observer/observer_unit_test.go`
- **Package:** `package observer`
- **Tests (3):**
  - `TestUnitSpanLifecycle`
  - `TestUnitObserverContextAccessors`
  - `TestUnitNoopObserver`

### `flowz/pipeline_unit_test.go`
- **Package:** `package main`
- **Tests (1):**
  - `TestUnitPipelineScenarios`

### `flowz/registry/registry_unit_test.go`
- **Package:** `package registry`
- **Tests (3):**
  - `TestUnitRegistryLifecycle`
  - `TestUnitRegistryTypeMismatch`
  - `TestUnitRegistryErrorsAndPanics`

### `flowz/retry/retry_unit_test.go`
- **Package:** `package retry`
- **Tests (2):**
  - `TestUnitRetryDo`
  - `TestUnitRetryPoll`

### `flowz/scheduler/scheduler_loop_unit_test.go`
- **Package:** `package scheduler`
- **Tests (1):**
  - `TestUnitSchedulerLoopConcurrencyCap`

### `flowz/scheduler/scheduler_unit_test.go`
- **Package:** `package scheduler`
- **Tests (7):**
  - `TestUnitSchedulerLifecycle`
  - `TestUnitSchedulerErrorAggregation`
  - `TestUnitSchedulerCancellation`
  - `TestUnitSchedulerPanicRecovery`
  - `TestUnitSchedulerUncompletedTaskStall`
  - `TestUnitSchedulerFinalizer`
  - `TestUnitSchedulerConsumerFirstPriority`

### `flowz/task/task_local_unit_test.go`
- **Package:** `package task`
- **Tests (3):**
  - `TestUnitLocalTaskRoutineDemand`
  - `TestUnitLocalTaskExecutionAndDrain`
  - `TestUnitLocalTaskPanicBarrier`

### `flowz/task/task_unit_test.go`
- **Package:** `package task`
- **Tests (2):**
  - `TestUnitTaskInterface`
  - `TestUnitTaskName`

## Module: `schemaz` (2 files, 3 tests)

### `schemaz/rulez/rulez_apply_unit_test.go`
- **Package:** `package rulez`
- **Tests (1):**
  - `TestUnitEngineApply`

### `schemaz/rulez/rulez_json_unit_test.go`
- **Package:** `package rulez`
- **Tests (2):**
  - `TestUnitRuleJSONSerialization`
  - `TestUnitEngineJSONSerialization`
