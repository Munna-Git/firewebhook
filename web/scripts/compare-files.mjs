// Fails if two files differ (ignoring line endings), then deletes the second.
// Used by `npm run check:api` to catch a schema.d.ts that is out of date with
// docs/openapi.yaml.
import { readFileSync, rmSync } from "node:fs";

const [committed, fresh] = process.argv.slice(2);
const norm = (p) => readFileSync(p, "utf8").replace(/\r\n/g, "\n");
const same = norm(committed) === norm(fresh);
rmSync(fresh, { force: true });
if (!same) {
  console.error(`${committed} is out of date with docs/openapi.yaml. Run: npm run gen:api`);
  process.exit(1);
}
console.log(`${committed} matches docs/openapi.yaml`);
