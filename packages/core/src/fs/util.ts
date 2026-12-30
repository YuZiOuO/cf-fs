import { convert, type Permission } from "unix-permissions";
import type { Cred } from "./interface";

export function canAccess(
  cred: Cred,
  target: { uid: number; gid: number; permission: Permission },
  action: "read" | "write" | "execute",
) {
  if (cred.uid === 0) return true;
  const scope =
    cred.uid === target.uid
      ? "user"
      : cred.gid === target.gid || cred.groups?.includes(target.gid)
        ? "group"
        : "others";
  return Boolean(convert.object(target.permission)[scope]?.[action]);
}
