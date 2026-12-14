import { ApiError } from "@four-check/http-client";

const lockName = "student-refresh";
const leaseMs = 60_000;
const waitMs = 20_000;

function openDatabase(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open("four-check-student-locks", 1);
    request.onupgradeneeded = () => request.result.createObjectStore("locks");
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
    request.onblocked = () => reject(new Error("lock database blocked"));
  });
}
function updateLease(
  db: IDBDatabase,
  owner: string,
  release: boolean,
): Promise<boolean> {
  return new Promise((resolve, reject) => {
    const tx = db.transaction("locks", "readwrite");
    const store = tx.objectStore("locks");
    const get = store.get(lockName);
    let acquired = false;
    get.onsuccess = () => {
      const current: unknown = get.result;
      const lease =
        current &&
        typeof current === "object" &&
        "owner" in current &&
        "expiresAt" in current &&
        typeof current.owner === "string" &&
        typeof current.expiresAt === "number"
          ? { owner: current.owner, expiresAt: current.expiresAt }
          : null;
      if (release) {
        if (lease?.owner === owner) store.delete(lockName);
        return;
      }
      if (!lease || lease.expiresAt <= Date.now()) {
        store.put({ owner, expiresAt: Date.now() + leaseMs }, lockName);
        acquired = true;
      }
    };
    tx.oncomplete = () => resolve(acquired);
    tx.onerror = () => reject(tx.error);
    tx.onabort = () => reject(tx.error);
  });
}
function ownerId() {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (value) => value.toString(16).padStart(2, "0")).join(
    "",
  );
}

// Only non-secret lock metadata is stored. The lease expires if a tab crashes.
export async function withRefreshLock<T>(work: () => Promise<T>): Promise<T> {
  if (navigator.locks)
    return navigator.locks.request("four-check-student-refresh", work);
  if (typeof indexedDB === "undefined")
    throw new ApiError(
      503,
      "REFRESH_UNAVAILABLE",
      "浏览器不支持安全续期，请重新登录。",
    );
  const db = await openDatabase();
  const owner = ownerId();
  const deadline = Date.now() + waitMs;
  try {
    while (!(await updateLease(db, owner, false))) {
      if (Date.now() >= deadline)
        throw new ApiError(
          503,
          "REFRESH_BUSY",
          "其他页面正在续期，请稍后重试。",
        );
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
    try {
      return await work();
    } finally {
      await updateLease(db, owner, true);
    }
  } finally {
    db.close();
  }
}
