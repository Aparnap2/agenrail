package main

import (
	_ "github.com/asg017/sqlite-vec-go-bindings/ncruces"
	_ "github.com/ncruces/go-sqlite3/driver"
	"github.com/pocketbase/pocketbase"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/runner"
)

var _ = pocketbase.New
var _ = llmagent.New
var _ = runner.New

func main() {}
