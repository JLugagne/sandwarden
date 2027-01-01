import { Link } from "react-router-dom";
import { Badge, Description, DescriptionList, Panel } from "@/components/ui";
import type { SandboxDetail } from "@/types";

const MODE_META: Record<string, { label: string; tone: "neutral" | "accent" | "warning" }> = {
  off: { label: "off", tone: "warning" },
  readonly: { label: "readonly", tone: "accent" },
  readwrite: { label: "readwrite", tone: "neutral" },
};

export function SkillsTab({ detail }: { name: string; detail: SandboxDetail }) {
  const mode = detail.skills_mode || "";
  const meta = MODE_META[mode];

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
        {mode ? (
          <DescriptionList>
            <Description label="Skills mode">
              {meta ? <Badge tone={meta.tone}>{meta.label}</Badge> : <Badge>{mode}</Badge>}
            </Description>
          </DescriptionList>
        ) : null}
      </div>
    </Panel>
  );
}
