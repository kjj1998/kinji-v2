import { usernameClient } from "better-auth/client/plugins";
import { createAuthClient } from "better-auth/react";

// Same origin as the app, so no baseURL: requests go to /api/auth/*.
export const authClient = createAuthClient({ plugins: [usernameClient()] });
