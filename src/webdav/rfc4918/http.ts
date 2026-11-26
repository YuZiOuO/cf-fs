import type { IfCondition, IfHeader, IfList } from "./types";
import type { Path, EntityTag } from "../core/types";
import { HTTPException } from "hono/http-exception";
import { decodePath } from "../../path";

const invalidIf = () =>
  new HTTPException(400, { message: "Invalid If header" });

interface IfMatchContext {
  etag?: EntityTag;
  lockTokens: ReadonlySet<string>;
}

export const parseIfHeader = (header: string): IfHeader => {
  const value = header.trim();
  if (!value) return [];

  let index = 0;
  const lists: IfList[] = [];
  const skipSpace = () => {
    while (index < value.length && /\s/.test(value[index])) index += 1;
  };
  const parseDelimited = (close: string) => {
    const end = value.indexOf(close, index + 1);
    if (end === -1) throw invalidIf();
    const content = value.slice(index + 1, end);
    index = end + 1;
    return content;
  };
  const parseEtag = (): EntityTag => {
    const etag = parseDelimited("]");
    if (!/^(?:W\/)?"/.test(etag) || !etag.endsWith('"')) throw invalidIf();
    return etag as EntityTag;
  };
  const parseCondition = (): IfCondition => {
    skipSpace();
    let not = false;
    if (
      value.slice(index, index + 3).toLowerCase() === "not" &&
      (index + 3 === value.length || /\s/.test(value[index + 3]))
    ) {
      not = true;
      index += 3;
      skipSpace();
    }
    if (value[index] === "<")
      return {
        kind: "state-token",
        token: parseDelimited(">"),
        ...(not ? { not } : {}),
      };
    if (value[index] === "[")
      return {
        kind: "entity-tag",
        etag: parseEtag(),
        ...(not ? { not } : {}),
      };
    throw invalidIf();
  };
  const parseList = (resource?: Path): IfList => {
    skipSpace();
    if (value[index] !== "(") throw invalidIf();
    index += 1;
    const conditions: IfCondition[] = [];
    while (true) {
      skipSpace();
      if (value[index] === ")") {
        index += 1;
        break;
      }
      if (index >= value.length) throw invalidIf();
      conditions.push(parseCondition());
    }
    if (!conditions.length) throw invalidIf();
    return { ...(resource ? { resource } : {}), conditions };
  };
  const parseResource = (): Path => {
    const tag = parseDelimited(">");
    try {
      const pathname = tag.startsWith("/") ? tag : new URL(tag).pathname;
      return decodePath(pathname);
    } catch {
      throw invalidIf();
    }
  };

  if (value[index] === "<") {
    while (index < value.length) {
      const resource = parseResource();
      do {
        lists.push(parseList(resource));
        skipSpace();
      } while (index < value.length && value[index] === "(");
    }
  } else {
    while (index < value.length) {
      lists.push(parseList());
    }
  }
  return lists;
};

export const ifHeaderMatches = async (
  header: IfHeader,
  requestPath: Path,
  contextFor: (path: Path) => Promise<IfMatchContext>,
) => {
  for (const list of header) {
    const resource = list.resource ?? requestPath;
    const context = await contextFor(resource);
    if (
      list.conditions.every((condition) => {
        const matches =
          condition.kind === "entity-tag"
            ? context.etag === condition.etag
            : condition.token !== "DAV:no-lock" &&
              context.lockTokens.has(condition.token);
        return condition.not ? !matches : matches;
      })
    )
      return true;
  }
  return false;
};
