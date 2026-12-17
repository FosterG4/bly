import nextVitals from "eslint-config-next/core-web-vitals";
import nextTs from "eslint-config-next/typescript";

const eslintConfig = [
  ...nextVitals,
  ...nextTs,
  {
    ignores: [".next/**", "node_modules/**", "playwright-report/**", "test-results/**", "coverage/**"],
  },
  {
    rules: {
      "@typescript-eslint/no-explicit-any": "off",
      // Dialog/form sync and async data fetching legitimately set state when
      // props or `open` change; React 19's lint rule flags the common pattern.
      "react-hooks/set-state-in-effect": "off",
    },
  },
];

export default eslintConfig;
