package godevgofiles

import "github.com/infinity6-ai/gox/commonz/logz"

type tlogger logz.Type

var logger = logz.Create(tlogger(true))
