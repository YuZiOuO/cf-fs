import { normalize, relative } from "node:path/posix";

export const fromPathname = (pathname: string) => {
  const decodedPath = decodeURIComponent(pathname);
  if (decodedPath.includes("\0") || decodedPath.split("/").includes(".."))
    throw new Error("Invalid path");
  return normalize(`/${decodedPath}`).replace(/\/+$/, "") || "/";
};

export const toPathname = (path: string, directory = false) =>
  path === "/"
    ? "/"
    : `/${path
        .slice(1)
        .split("/")
        .map(encodeURIComponent)
        .join("/")}${directory ? "/" : ""}`;

export const isWithin = (path: string, parent: string) => {
  const rel = relative(parent, path);
  return rel !== ".." && !rel.startsWith("../");
};
