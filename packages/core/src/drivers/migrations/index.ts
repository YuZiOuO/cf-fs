/// <reference types="vite/client" />

const migrations = Object.entries(
  import.meta.glob<string>("./*.sql", {
    eager: true,
    query: "?raw",
    import: "default",
  }),
).sort(([a], [b]) => a.localeCompare(b));

export function migrate(storage: DurableObjectStorage) {
  const { sql } = storage;
  sql.exec(`CREATE TABLE IF NOT EXISTS migrations (name TEXT PRIMARY KEY)`);
  const applied = new Set(
    sql
      .exec<{ name: string }>(`SELECT name FROM migrations`)
      .toArray()
      .map((r) => r.name),
  );
  for (const [name, query] of migrations) {
    if (applied.has(name)) continue;
    storage.transactionSync(() => {
      sql.exec(query);
      sql.exec(`INSERT INTO migrations (name) VALUES (?)`, name);
    });
  }
}
