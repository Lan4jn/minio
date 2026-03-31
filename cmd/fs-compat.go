package cmd

import (
	"encoding/json"
	"context"
	"io"
)

var errFreshDisk = errUnformattedDisk

func jsonLoad(r io.ReadSeeker, v interface{}) error {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return json.NewDecoder(r).Decode(v)
}

func jsonSave(w io.Writer, v interface{}) error {
	if seeker, ok := w.(io.Seeker); ok {
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}
	if truncater, ok := w.(interface{ Truncate(int64) error }); ok {
		if err := truncater.Truncate(0); err != nil {
			return err
		}
		if seeker, ok := w.(io.Seeker); ok {
			if _, err := seeker.Seek(0, io.SeekStart); err != nil {
				return err
			}
		}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")
	return enc.Encode(v)
}

type fsIntDataUpdateTracker struct {
	debug bool
}

func (fsIntDataUpdateTracker) start(context.Context, string) {}

var intDataUpdateTracker fsIntDataUpdateTracker

func NSUpdated(bucket, object string) {}

func (d *dataUsageCache) keepBuckets(buckets []BucketInfo) {
	rootHash := d.rootHash()
	root, ok := d.Cache[rootHash.Key()]
	if !ok {
		root = dataUsageEntry{}
	}
	if root.Children == nil {
		root.Children = make(dataUsageHashMap, len(buckets))
	}

	keep := make(map[string]struct{}, len(buckets))
	for _, b := range buckets {
		h := hashPath(b.Name)
		keep[h.Key()] = struct{}{}
		root.addChild(h)
	}
	for child := range root.Children {
		if _, ok := keep[child]; ok {
			continue
		}
		delete(root.Children, child)
		d.deleteRecursive(dataUsageHash(child))
	}
	d.Cache[rootHash.Key()] = root
}
