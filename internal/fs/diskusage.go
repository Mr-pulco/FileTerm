package fs

import (
	"context"
	"os"
	"path/filepath"
	"sort"
)

// DiskUsageItem represents one immediate child of root with its total recursive size.
type DiskUsageItem struct {
	Name    string
	Path    string
	IsDir   bool
	Size    int64
	Files   int
	Percent float64
}

// ScanDiskUsage calculates recursive sizes for all immediate children of root.
func ScanDiskUsage(ctx context.Context, root string) ([]DiskUsageItem, int64, error) {
	des, err := os.ReadDir(root)
	if err != nil {
		return nil, 0, err
	}

	items := make([]DiskUsageItem, 0, len(des))
	var grandTotal int64

	for _, de := range des {
		if ctx.Err() != nil {
			return items, grandTotal, ctx.Err()
		}
		full := filepath.Join(root, de.Name())
		item := DiskUsageItem{
			Name:  de.Name(),
			Path:  full,
			IsDir: de.IsDir(),
		}
		if !de.IsDir() {
			if info, err := de.Info(); err == nil {
				item.Size = info.Size()
				item.Files = 1
			}
		} else {
			_ = filepath.WalkDir(full, func(_ string, d os.DirEntry, walkErr error) error {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if walkErr != nil {
					return nil
				}
				if !d.IsDir() {
					if info, err := d.Info(); err == nil {
						item.Size += info.Size()
						item.Files++
					}
				}
				return nil
			})
		}
		grandTotal += item.Size
		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Size != items[j].Size {
			return items[i].Size > items[j].Size
		}
		return items[i].Name < items[j].Name
	})

	if grandTotal > 0 {
		for i := range items {
			items[i].Percent = float64(items[i].Size) * 100.0 / float64(grandTotal)
		}
	}
	return items, grandTotal, nil
}
