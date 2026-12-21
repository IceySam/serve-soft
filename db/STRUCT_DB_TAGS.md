# Struct Tag DB Constraints Reference

This package derives SQL schemas and migrations directly from Go model structs using three struct tags: `json`, `db`, and `fk`.

## 1. Column Naming (`json`)
| Tag | Behavior |
| :--- | :--- |
| `json:"email"` | Uses `email` as the SQL column name. |
| `json:"email,omitempty"` | Uses `email` (ignores options after `,`). |
| `json:"-"` | Skips the field completely (not added to DB). |
| *(no tag)* | Falls back to the exported Go field name. |

*Primary key detection:* A column whose lowercased name matches `q.PKColumn` automatically becomes `BIGSERIAL PRIMARY KEY` (Postgres) or `BIGINT AUTO_INCREMENT PRIMARY KEY` (MySQL). Any `db` constraints on the PK are ignored.

---

## 2. Column Constraints (`db`)
Separate multiple directives with a **semicolon (`;`)** so commas inside `CHECK (... IN (...))` stay intact.

| Directive | Generated SQL (Postgres) | Generated SQL (MySQL) | Notes |
| :--- | :--- | :--- | :--- |
| `not_null` / `notnull` | `NOT NULL` | `NOT NULL` | Adding to an *existing* table requires `default:...`. |
| `unique` | `UNIQUE` | `UNIQUE` | Creates an inline unique constraint. |
| `default:NOW()` | `DEFAULT NOW()` | `DEFAULT CURRENT_TIMESTAMP` | Also accepts `current_timestamp`. |
| `default:true` | `DEFAULT true` | `DEFAULT 1` | Case-insensitive. |
| `default:false` | `DEFAULT false` | `DEFAULT 0` | Case-insensitive. |
| `default:'member'` | `DEFAULT 'member'` | `DEFAULT 'member'` | Quote string literals with single quotes `'...'`. |
| `default:0` | `DEFAULT 0` | `DEFAULT 0` | Numeric defaults passed through as-is. |
| `check:<expr>` | `CHECK (<expr>)` | `CHECK (<expr>)` | Enforced in MySQL 8.0.16+. |

---

## 3. Foreign Key Relations (`fk`)
Foreign keys are applied in a **second pass** after all `CREATE TABLE` and `ADD COLUMN` statements (so struct order in `models ...any` does not matter), and dropped **first** on `MigrateDown`.

| Tag | Generated SQL |
| :--- | :--- |
| `fk:"tenant(id)"` | `ALTER TABLE <table> ADD CONSTRAINT fk_<table>_<col> FOREIGN KEY (<col>) REFERENCES tenant(id);` |
| `fk:"tenant(id) ON DELETE CASCADE"` | `... REFERENCES tenant(id) ON DELETE CASCADE;` |
| `fk:"tenant(id) ON DELETE SET NULL"` | `... REFERENCES tenant(id) ON DELETE SET NULL;` |
| `fk:"role(code) ON UPDATE CASCADE"` | `... REFERENCES role(code) ON UPDATE CASCADE;` |

---

## 4. Complete Example
```go
type User struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email" db:"not_null;unique"`
	Name      string    `json:"name" db:"not_null"`
	Role      string    `json:"role" db:"not_null;default:'member';check:role IN ('admin', 'member')"`
	IsEnabled bool      `json:"is_enabled" db:"not_null;default:true"`
	TenantID  int64     `json:"tenant_id" db:"not_null" fk:"tenant(id) ON DELETE CASCADE"`
	CreatedAt time.Time `json:"created_at" db:"not_null;default:NOW()"`
	UpdatedAt time.Time `json:"updated_at" db:"default:NOW()"`
	Ignored   string    `json:"-"`
}
