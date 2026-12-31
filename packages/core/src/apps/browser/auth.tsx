import { useEffect, useState } from "hono/jsx/dom";

export function AuthStatus({ onLogin }: { onLogin: () => Promise<void> }) {
  const [signedIn, setSignedIn] = useState<boolean>();

  useEffect(() => {
    void fetch("/__cf_fs/share/list", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    })
      .then((res) => setSignedIn(res.ok))
      .catch(() => setSignedIn(false));
  }, []);

  if (signedIn === undefined) return null;
  if (signedIn) return <output>Signed in</output>;

  return (
    <button
      type="button"
      onClick={async () => {
        const ok = await fetch("/", { method: "OPTIONS" })
          .then((res) => res.ok)
          .catch(() => false);
        if (!ok) return;
        setSignedIn(true);
        await onLogin();
      }}
    >
      Login
    </button>
  );
}
