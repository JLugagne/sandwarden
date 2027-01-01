import { Link } from "react-router-dom";
import { Panel } from "@/components/ui";

export function SkillsTab() {
  return (
    <Panel
      title="Skills"
      description="Skills are managed globally via sbx skills instead of per sandbox or profile."
      actions={
        <Link to="/skills" className="text-xs text-accent hover:underline">
          Manage global skills
        </Link>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted">
          Install, update, import, or remove skills from the global{" "}
          <Link to="/skills" className="text-accent hover:underline">
            Skills
          </Link>{" "}
          page. Each sandbox mounts the global store according to its skills mode configured at creation time.
        </p>
      </div>
    </Panel>
  );
}
