package geom

// tableHashes 是 TestTablesHash 鎖定的內容雜湊；只有規則改變（rules_version 加一）時才更新。
var tableHashes = map[string]string{
	"trig_table.go 數值":  "fbb0cd09b8a8802c8c92b6d9edfed7a2b468aebcb5585ee50d2e80966509d6ff",
	"shared/paths.json": "c838686b1d131751f7995986fe1c2af941b23682094a79368c604175efc4fb70",
	"shared/trig.json":  "f916c224c865068baff0e73c24886bc9ee065499fc2ebfb4c4c223ff946f14c2",
}
