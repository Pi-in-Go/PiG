export const CANONICAL_HOST_PREFIX = "@earendil-works/pi-roam/v1";
export const UPSTREAM_ALIAS_HOST_PREFIX = "@earendil-works/p4/v1";
export const LEGACY_HOST_PREFIX = "@pig-roam/app/v1";

export const HOST_NAMESPACES = [
  CANONICAL_HOST_PREFIX,
  UPSTREAM_ALIAS_HOST_PREFIX,
  LEGACY_HOST_PREFIX,
] as const;

export type HostNamespaceKind =
  | "canonical"
  | "upstream-alias"
  | "legacy"
  | "core"
  | "unknown";

export interface ResolvedHostSpecifier {
  readonly input: string;
  readonly namespace: HostNamespaceKind;
  readonly canonical: string;
  readonly subpath: string;
}

const CORE_HOST_PACKAGES: Record<string, true> = {
  react: true,
  "react/jsx-runtime": true,
  "react-dom": true,
  "react-dom/client": true,
  "@earendil-works/elanor-react": true,
  marked: true,
  "@earendil-works/elanor-markdown/core": true,
  "@earendil-works/elanor-markdown/react": true,
  "@base-ui/react/accordion": true,
  "@base-ui/react/autocomplete": true,
  "@base-ui/react/button": true,
  "@base-ui/react/collapsible": true,
  "@base-ui/react/context-menu": true,
  "@base-ui/react/popover": true,
  "@base-ui/react/tooltip": true,
};

function matchNamespacePrefix(specifier: string, prefix: string): string | null {
  if (specifier === prefix) {
    return "";
  }
  if (specifier.startsWith(prefix + "/")) {
    return specifier.slice(prefix.length);
  }
  return null;
}

export function canonicalizeHostSpecifier(specifier: string): ResolvedHostSpecifier {
  const canonicalSub = matchNamespacePrefix(specifier, CANONICAL_HOST_PREFIX);
  if (canonicalSub !== null) {
    return {
      input: specifier,
      namespace: "canonical",
      canonical: CANONICAL_HOST_PREFIX + canonicalSub,
      subpath: canonicalSub,
    };
  }

  const aliasSub = matchNamespacePrefix(specifier, UPSTREAM_ALIAS_HOST_PREFIX);
  if (aliasSub !== null) {
    return {
      input: specifier,
      namespace: "upstream-alias",
      canonical: CANONICAL_HOST_PREFIX + aliasSub,
      subpath: aliasSub,
    };
  }

  const legacySub = matchNamespacePrefix(specifier, LEGACY_HOST_PREFIX);
  if (legacySub !== null) {
    return {
      input: specifier,
      namespace: "legacy",
      canonical: LEGACY_HOST_PREFIX + legacySub,
      subpath: legacySub,
    };
  }

  if (Object.prototype.hasOwnProperty.call(CORE_HOST_PACKAGES, specifier)) {
    return {
      input: specifier,
      namespace: "core",
      canonical: specifier,
      subpath: "",
    };
  }

  return {
    input: specifier,
    namespace: "unknown",
    canonical: specifier,
    subpath: "",
  };
}

export function isHostPackage(specifier: string): boolean {
  return canonicalizeHostSpecifier(specifier).namespace !== "unknown";
}

export interface HostModuleRegistry {
  resolve(specifier: string): unknown;
  has(specifier: string): boolean;
  register(specifier: string, mod: unknown): void;
  registerContract(subpath: string, mod: unknown): void;
  listSpecifiers(): string[];
}

export function createHostModuleRegistry(
  initialModules: Record<string, unknown> = {},
): HostModuleRegistry {
  const modules = new Map<string, unknown>();

  const register = (specifier: string, mod: unknown): void => {
    const parsed = canonicalizeHostSpecifier(specifier);
    modules.set(parsed.canonical, mod);
  };

  for (const [specifier, mod] of Object.entries(initialModules)) {
    register(specifier, mod);
  }

  const lookup = (specifier: string): { found: boolean; value: unknown } => {
    const parsed = canonicalizeHostSpecifier(specifier);
    if (modules.has(parsed.canonical)) {
      return { found: true, value: modules.get(parsed.canonical) };
    }
    if (parsed.namespace === "legacy") {
      const canonicalFallback = CANONICAL_HOST_PREFIX + parsed.subpath;
      if (modules.has(canonicalFallback)) {
        return { found: true, value: modules.get(canonicalFallback) };
      }
    }
    return { found: false, value: undefined };
  };

  return {
    resolve(specifier: string): unknown {
      const hit = lookup(specifier);
      if (!hit.found) {
        throw new Error(`Unknown PiG Roam host module: ${specifier}`);
      }
      return hit.value;
    },

    has(specifier: string): boolean {
      return lookup(specifier).found;
    },

    register,

    registerContract(subpath: string, mod: unknown): void {
      const normalized = subpath.startsWith("/") ? subpath : `/${subpath}`;
      modules.set(CANONICAL_HOST_PREFIX + normalized, mod);
    },

    listSpecifiers(): string[] {
      return Array.from(modules.keys()).sort();
    },
  };
}
