import { Icon } from "./Icon";
import { t } from "./i18n";

/**
 * Says whose figures these are. The host keeps the brand blue; everything about a virtual machine is
 * violet, so the two kinds of monitoring are told apart by word, icon and colour.
 */
export function ScopeTag({ scope, name }: { scope: "host" | "vm"; name?: string }) {
  return (
    <span className={"scope-tag " + scope}>
      <Icon name={scope === "vm" ? "vms" : "logo"} />
      <span>
        {scope === "vm" ? t.scopeVM : t.scopeHost}
        {name && " · " + name}
      </span>
    </span>
  );
}
