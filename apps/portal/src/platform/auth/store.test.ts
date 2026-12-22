import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createPortalAuthStore } from "./store";

const user = {
  sub: "user-1",
  username: "alice",
  userType: 4,
  tenantId: "tenant-1",
  tenantName: "Tenant"
};

const adminUser = {
  sub: "admin-1",
  username: "operator",
  userType: 2,
  tenantId: "",
  tenantName: ""
};

const tenantOperationsUser = {
  sub: "admin-1",
  username: "operator",
  userType: 3,
  tenantId: "tenant-ops",
  tenantName: "Operations Tenant"
};

function makeOptions(prefix: string, overrides: Partial<Parameters<typeof createPortalAuthStore>[0]> = {}) {
  return {
    storeId: `auth-${prefix}`,
    storagePrefix: `test-auth-${prefix}`,
    expectedUserTypes: [4],
    login: vi.fn().mockResolvedValue({ accessToken: "access-1", expiresIn: 3600, refreshExpiresIn: 604800 }),
    refreshToken: vi.fn().mockResolvedValue({ accessToken: "access-refresh", expiresIn: 3600, refreshExpiresIn: 604700 }),
    recentAuth: vi.fn().mockResolvedValue({ message: "重新认证成功" }),
    logout: vi.fn().mockResolvedValue({ success: true }),
    getCurrentUser: vi.fn().mockResolvedValue(user),
    ...overrides
  };
}

beforeEach(() => {
  setActivePinia(createPinia());
  localStorage.clear();
  sessionStorage.clear();
});

afterEach(() => {
  localStorage.clear();
  sessionStorage.clear();
});

describe("Portal auth memory and cookie session", () => {
  it("keeps access and refresh tokens out of Web Storage", async () => {
    const options = makeOptions("login");
    const store = createPortalAuthStore(options)();

    await store.login("alice", "password");

    expect(store.accessToken).toBe("access-1");
    expect(localStorage.getItem(`${options.storagePrefix}:accessToken`)).toBeNull();
    expect(localStorage.getItem(`${options.storagePrefix}:refreshToken`)).toBeNull();
    expect(localStorage.getItem(`${options.storagePrefix}:expiresIn`)).toBeNull();
    expect("refreshToken" in store).toBe(false);
    store.stopAutoRefresh();
  });

  it("rebuilds in-memory access state from the HttpOnly-cookie refresh path", async () => {
    const options = makeOptions("reload");
    sessionStorage.setItem(`${options.storagePrefix}:userInfo`, JSON.stringify(user));
    const store = createPortalAuthStore(options)();

    await store.ensureSession();

    expect(options.refreshToken).toHaveBeenCalledOnce();
    expect(store.accessToken).toBe("access-refresh");
    expect(store.userInfo?.sub).toBe(user.sub);
    store.stopAutoRefresh();
  });

  it("does not let another tab overwrite this tab's identity", async () => {
    const options = makeOptions("tabs");
    const store = createPortalAuthStore(options)();
    store.init();

    window.dispatchEvent(
      new StorageEvent("storage", {
        key: `${options.storagePrefix}:userInfo`,
        newValue: JSON.stringify(user),
        storageArea: window.localStorage
      })
    );
    await Promise.resolve();
    expect(options.refreshToken).not.toHaveBeenCalled();
    expect(store.userInfo).toBeNull();
    store.stopAutoRefresh();
  });

  it("delegates recent authentication without replacing the access token", async () => {
    const recentAuth = vi.fn().mockResolvedValue({ message: "重新认证成功" });
    const options = makeOptions("reauth", { recentAuth });
    const store = createPortalAuthStore(options)();
    await store.login("alice", "password");

    await store.reauthenticate("current-password", "123456");

    expect(recentAuth).toHaveBeenCalledWith("current-password", "123456");
    expect(store.accessToken).toBe("access-1");
    store.stopAutoRefresh();
  });

  it("enters and exits tenant operations without persisting either access token", async () => {
    const getCurrentUser = vi.fn()
      .mockResolvedValueOnce(adminUser)
      .mockResolvedValueOnce(tenantOperationsUser);
    const options = makeOptions("tenant-operations", {
      expectedUserTypes: [2, 3],
      getCurrentUser
    });
    const store = createPortalAuthStore(options)();
    await store.login("operator", "password");

    await store.enterTenantOperations({
      accessToken: "tenant-operations-token",
      expiresIn: 3600,
      tenantId: "tenant-ops",
      tenantName: "Operations Tenant"
    });

    expect(store.accessToken).toBe("tenant-operations-token");
    expect(store.userType).toBe(3);
    expect(store.tenantName).toBe("Operations Tenant");
    expect(store.isTenantOperations).toBe(true);
    expect(localStorage.getItem(`${options.storagePrefix}:accessToken`)).toBeNull();
    expect(JSON.parse(sessionStorage.getItem(`${options.storagePrefix}:userInfo`) || "{}").userType).toBe(2);

    expect(store.exitTenantOperations()).toBe(true);
    expect(store.accessToken).toBe("access-1");
    expect(store.userType).toBe(2);
    expect(store.isTenantOperations).toBe(false);
    store.stopAutoRefresh();
  });
});

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

describe("Portal auth asynchronous session boundaries", () => {
  it("does not revert a newer profile to an older tenant name snapshot", async () => {
    const initial = { ...user, tenantName: "Old tenant name" };
    const old = deferred<typeof initial>();
    const getCurrentUser = vi.fn().mockResolvedValueOnce(initial)
      .mockReturnValueOnce(old.promise).mockResolvedValueOnce({ ...initial, tenantName: "New tenant name" });
    const store = createPortalAuthStore(makeOptions("ordered", { getCurrentUser }))();
    await store.login("alice", "password");
    const stale = store.fetchUserInfo();
    await store.fetchUserInfo();
    old.resolve(initial);
    await stale;
    expect(store.userInfo).toMatchObject({ tenantName: "New tenant name" });
    store.stopAutoRefresh();
  });

  it("ignores an old profile after a different login", async () => {
    const old = deferred<typeof user>();
    const bob = { ...user, sub: "user-2", username: "bob" };
    const getCurrentUser = vi.fn().mockResolvedValueOnce(user)
      .mockReturnValueOnce(old.promise).mockResolvedValueOnce(bob);
    const store = createPortalAuthStore(makeOptions("sessions", { getCurrentUser }))();
    await store.login("alice", "password");
    const stale = store.ensureSession({ force: true });
    const rejected = expect(stale).rejects.toThrow("登录会话已变化");
    await store.login("bob", "password");
    old.resolve(user);
    await rejected;
    expect(store.userInfo?.sub).toBe(bob.sub);
    store.stopAutoRefresh();
  });

  it.each([true, false])("late refresh (success=%s) cannot replace or clear new login", async (success) => {
    const old = deferred<{ accessToken: string; expiresIn: number; refreshExpiresIn: number }>();
    const refreshToken = vi.fn().mockReturnValueOnce(old.promise);
    const login = vi.fn().mockResolvedValueOnce({ accessToken: "old", expiresIn: 3600, refreshExpiresIn: 3600 })
      .mockResolvedValueOnce({ accessToken: "new", expiresIn: 3600, refreshExpiresIn: 3600 });
    const store = createPortalAuthStore(makeOptions("refresh-" + success, { refreshToken, login }))();
    await store.login("alice", "password");
    const stale = store.refreshAccessToken();
    const rejected = expect(stale).rejects.toThrow("登录会话已变化");
    await vi.waitFor(() => expect(refreshToken).toHaveBeenCalledOnce());
    await store.login("bob", "password");
    if (success) old.resolve({ accessToken: "late", expiresIn: 3600, refreshExpiresIn: 3600 });
    else old.reject(new Error("old session invalid"));
    await rejected;
    expect(store.accessToken).toBe("new");
    expect(store.isAuthenticated).toBe(true);
    store.stopAutoRefresh();
  });

  it("does not apply a late tenant operation profile after exiting", async () => {
    const old = deferred<typeof tenantOperationsUser>();
    const getCurrentUser = vi.fn().mockResolvedValueOnce(adminUser).mockReturnValueOnce(old.promise);
    const store = createPortalAuthStore(makeOptions("tenant-epoch", { expectedUserTypes: [2, 3], getCurrentUser }))();
    await store.login("operator", "password");
    const enter = store.enterTenantOperations({
      accessToken: "tenant", expiresIn: 3600, tenantId: "tenant-ops", tenantName: "Tenant"
    });
    const rejected = expect(enter).rejects.toThrow("登录会话已变化");
    expect(store.exitTenantOperations()).toBe(true);
    old.resolve(tenantOperationsUser);
    await rejected;
    expect(store.userInfo?.userType).toBe(2);
    expect(store.accessToken).toBe("access-1");
    store.stopAutoRefresh();
  });
});
