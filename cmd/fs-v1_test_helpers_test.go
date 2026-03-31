package cmd

import (
	"context"
	"testing"
)

type fsTestObjectLayer interface {
	ObjectLayer
	MakeBucketWithLocation(ctx context.Context, bucket string, opts MakeBucketOptions) error
}

func initFSObjects(disk string, t testing.TB) fsTestObjectLayer {
	t.Helper()

	obj, _, err := initObjectLayer(context.Background(), mustGetPoolEndpoints(0, disk))
	if err != nil {
		t.Fatal(err)
	}

	newTestConfig(globalMinioDefaultRegion, obj)
	initAllSubsystems(GlobalContext)
	fsObj, ok := obj.(fsTestObjectLayer)
	if !ok {
		t.Fatalf("expected fs-compatible object layer, got %T", obj)
	}
	return fsObj
}
