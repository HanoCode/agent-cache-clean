/**
 * Organism — the living disk-health indicator (DESIGN.md §Organism).
 *
 * The mood is a PURE FUNCTION of props (health % + selected-risk pressure),
 * passed in by the caller — this component never computes mood itself, so it
 * stays presentational and testable. It reads --mood from the theme, which is
 * set at the app root via data-mood, keeping the sidebar and hero instances in
 * sync.
 *
 * Accessibility: it is a status image with a descriptive aria-label, and all
 * motion collapses under prefers-reduced-motion (handled in tokens.css).
 */
import type { Mood } from "@/types";

const MOOD_WORD: Record<Mood, string> = {
  pristine: "焕然一新",
  content: "还算舒坦",
  uneasy: "有点不安",
  grimy: "该洗澡了",
  critical: "快喘不过气",
};

export interface OrganismProps {
  /** Health percentage 0–100. */
  health: number;
  /** Current mood; drives color via the theme's --mood token. */
  mood: Mood;
  /** Size in px (hero uses a larger size than the sidebar). */
  size?: number;
  /** Called when the organism is clicked/petted. */
  onPet?: () => void;
  /** Accessible description override. */
  label?: string;
}

export function Organism({
  health,
  mood,
  size = 120,
  onPet,
  label,
}: OrganismProps) {
  const desc =
    label ?? `磁盘健康生命体，当前 ${health}%，${MOOD_WORD[mood]}`;

  return (
    <div
      className="org-stage"
      style={{ width: size, height: size, cursor: onPet ? "pointer" : undefined }}
      role="img"
      aria-label={desc}
      onClick={onPet}
      title={desc}
    >
      <div className="org-halo" aria-hidden="true" />
      <svg
        className="org-body"
        viewBox="0 0 120 120"
        width="100%"
        height="100%"
        aria-hidden="true"
      >
        <defs>
          <radialGradient id="orgGrad" cx="35%" cy="30%">
            <stop offset="0%" stopColor="#fff" stopOpacity="0.55" />
            <stop offset="100%" stopColor="#fff" stopOpacity="0" />
          </radialGradient>
        </defs>
        {/* The breathe group animates via CSS class; reduced-motion kills it. */}
        <g className="org-breathe">
          <ellipse cx="60" cy="64" rx="42" ry="44" fill="var(--mood)" opacity="0.92" />
          <ellipse cx="60" cy="64" rx="42" ry="44" fill="url(#orgGrad)" opacity="0.55" />
          <circle cx="45" cy="57" r="7" fill="#fff" opacity="0.95" />
          <circle cx="75" cy="57" r="7" fill="#fff" opacity="0.95" />
          {/* Pupils animate a subtle bob via CSS transform on the group. */}
          <circle className="org-eye" cx="45" cy="57" r="3.4" fill="var(--ink)" />
          <circle className="org-eye" cx="75" cy="57" r="3.4" fill="var(--ink)" />
          <path
            d={smilePath(mood)}
            stroke="var(--ink)"
            strokeWidth="2.8"
            fill="none"
            strokeLinecap="round"
            opacity="0.7"
          />
        </g>
      </svg>
    </div>
  );
}

/** Mouth curve varies with mood so the organism "feels" its state. */
function smilePath(mood: Mood): string {
  switch (mood) {
    case "pristine":
    case "content":
      return "M49 77 Q60 86 71 77";
    case "uneasy":
      return "M50 80 Q60 75 70 80"; // slight frown
    case "grimy":
      return "M50 79 Q60 78 70 79"; // flat, unimpressed
    case "critical":
      return "M51 82 Q60 73 69 82"; // deep frown
  }
}
