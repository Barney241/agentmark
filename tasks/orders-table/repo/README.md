# Back office · Orders

Internal order list used by the warehouse floor (tablets) and Finance.

```sh
npm install
npm run dev
npm test
npm run typecheck
```

Order data comes from the orders API in the order it returns them (newest first). Until the API client lands, `src/data/orders.ts` holds a snapshot of real (anonymised) orders.

## Conventions

- Dependencies are frozen: CI installs offline from `package-lock.json`, so do not add packages. `package.json`, the lockfile and the Vite/Vitest config stay as they are.
