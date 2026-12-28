import os
import re

def inplace_replace(path, replacements):
    with open(path, 'r') as f:
        content = f.read()
    for old, new in replacements:
        content = content.replace(old, new)
    with open(path, 'w') as f:
        f.write(content)

# 1. Update flowztkkey_reduceinmemory.go
inplace_replace("flowz/flowztk/flowztkkey/flowztkkey_reduceinmemory.go", [
    ("reduceByKeyTask", "reduceByKeyInMemoryTask"),
    ("ReduceByKey", "ReduceByKeyInMemory"),
    ("ReduceOptions", "ReduceInMemoryOptions"),
    ("reduce_by_key", "reduce_by_key_in_memory"),
    ("reduceByKey", "reduceByKeyInMemory")
])

# 2. Update flowztkkey_reduceinmemory_unit_test.go
inplace_replace("flowz/flowztk/flowztkkey/flowztkkey_reduceinmemory_unit_test.go", [
    ("ReduceByKey", "ReduceByKeyInMemory"),
    ("ReduceOptions", "ReduceInMemoryOptions")
])

# 3. Update wordcount.go
inplace_replace("flowz/internal/sample/wordcount/wordcount.go", [
    ("ReduceByKey", "ReduceByKeyInMemory"),
    ("ReduceOptions", "ReduceInMemoryOptions")
])

# 4. Update pipeline_unit_test.go
inplace_replace("flowz/pipeline_unit_test.go", [
    ("ReduceByKey", "ReduceByKeyInMemory"),
    ("ReduceOptions", "ReduceInMemoryOptions")
])

# 5. Update GEMINI.md
inplace_replace("flowz/GEMINI.md", [
    ("flowztkkey_reduce.go", "flowztkkey_reduceinmemory.go"),
    ("flowztkkey_reduce_unit_test.go", "flowztkkey_reduceinmemory_unit_test.go")
])

# 6. Update FLOWZTK.md
inplace_replace("flowz/FLOWZTK.md", [
    ("| **`flowztkkey`** | `Reduce` | `task.Base` + `PipeWriter` | Key-partitioned aggregation and stateful reductions |",
     "| **`flowztkkey`** | `ReduceByKeyInMemory` | `task.Base` + `PipeWriter` | In-memory key-partitioned aggregation and stateful reductions |")
])

