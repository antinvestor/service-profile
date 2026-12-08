package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// hardDeleteOlderThan hard-deletes rows of model whose column is before cutoff.
// Each batch is the ids of at most limit matching rows. Two callers deleting
// the same ids remove those rows once; a short or empty batch ends the loop.
func hardDeleteOlderThan(
	ctx context.Context,
	db *gorm.DB,
	model any,
	column string,
	cutoff time.Time,
	limit int,
) (int64, error) {
	if limit <= 0 {
		return 0, errors.New("delete expired rows: limit must be positive")
	}
	table := "rows"
	if namer, ok := model.(interface{ TableName() string }); ok {
		table = namer.TableName()
	}

	var total int64
	var previous string
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}

		var ids []string
		err := db.Session(&gorm.Session{}).Unscoped().Model(model).
			Where(clause.Lt{Column: clause.Column{Name: column}, Value: cutoff}).
			Order("id").
			Limit(limit).
			Pluck("id", &ids).Error
		if err != nil {
			return total, fmt.Errorf("list expired %s: %w", table, err)
		}
		if len(ids) == 0 {
			return total, nil
		}

		result := db.Session(&gorm.Session{}).Unscoped().
			Where("id IN ?", ids).
			Delete(model)
		if result.Error != nil {
			return total, fmt.Errorf("delete expired %s: %w", table, result.Error)
		}
		if result.RowsAffected == 0 {
			if ids[0] == previous {
				return total, fmt.Errorf("delete expired %s: rows were not removed", table)
			}
			previous = ids[0]
			continue
		}

		previous = ""
		total += result.RowsAffected
		if len(ids) < limit {
			return total, nil
		}
	}
}
