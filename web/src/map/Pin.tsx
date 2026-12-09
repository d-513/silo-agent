import {
  Anchor, Banknote, Bomb, Building2, Camera, Car, Check, Church, CircleHelp, Crosshair, Eye, Factory, FileText, Flag, Flame, Fuel, Globe, GraduationCap,
  Hospital, Hotel, House, KeyRound, Landmark, Lock, type LucideIcon, Mail, MapPin, Mountain, Package, Plane, RadioTower, Satellite, Server, Shield, Ship,
  Smartphone, Star, Store, Tent, TrainFront, TreePine, TriangleAlert, Truck, User, Users, Warehouse, Waves, Wifi, X, Zap,
} from "lucide-react";
import { Tip } from "../Tip";
import type { Confidence, Tone } from "./mapData";
import { type IconName, PIN_HIT, type PinSize, pinPx } from "./pinNames";

const ICONS: Record<IconName, LucideIcon> = {
  pin: MapPin, flag: Flag, home: House, building: Building2, factory: Factory, warehouse: Warehouse, landmark: Landmark, church: Church, school: GraduationCap,
  hospital: Hospital, shop: Store, hotel: Hotel, tent: Tent, plane: Plane, ship: Ship, anchor: Anchor, train: TrainFront, car: Car, truck: Truck, fuel: Fuel,
  person: User, people: Users, camera: Camera, eye: Eye, target: Crosshair, phone: Smartphone, antenna: RadioTower, wifi: Wifi, server: Server,
  satellite: Satellite, alert: TriangleAlert, fire: Flame, blast: Bomb, shield: Shield, lock: Lock, key: KeyRound, money: Banknote, document: FileText,
  mail: Mail, globe: Globe, star: Star, question: CircleHelp, check: Check, cross: X, mountain: Mountain, tree: TreePine, water: Waves, power: Zap, package: Package,
};

// A tone as a fill with what is written on it, and as a line on paper.
const solid: Record<Tone, string> = {
  ink: "bg-ink text-on-ink",
  cobalt: "bg-cobalt text-on-accent",
  vermilion: "bg-vermilion text-on-accent",
  emerald: "bg-emerald text-on-accent",
  muted: "bg-ink-3 text-on-ink",
};
const line: Record<Tone, string> = {
  ink: "border-ink text-ink",
  cobalt: "border-cobalt text-cobalt",
  vermilion: "border-vermilion text-vermilion",
  emerald: "border-emerald text-emerald",
  muted: "border-ink-3 text-ink-3",
};

const text: Record<Tone, string> = { ink: "text-ink", cobalt: "text-cobalt", vermilion: "text-vermilion", emerald: "text-emerald", muted: "text-ink-3" };

/** PinIcon is a pin's icon alone, in its tone: what the legend shows for a layer whose places share one. */
export function PinIcon({ name, tone, size }: { name: IconName; tone: Tone; size: number }) {
  const Icon = ICONS[name];
  return <Icon aria-hidden size={size} strokeWidth={2.1} className={`shrink-0 ${text[tone]}`} />;
}

// Pin is one place on the map: a badge wearing its mark, else its icon, or a dot
// when it has neither. Certainty is drawn, not coloured: confirmed is filled,
// probable an outline, possible a dotted outline. It answers a press on at
// least PIN_HIT pixels, however small it is drawn.
export function Pin({ icon, mark, size, tone, confidence, label, on, onPick }: { icon: IconName | ""; mark: string; size: PinSize; tone: Tone; confidence: Confidence; label: string; on: boolean; onPick: () => void }) {
  const badge = !!icon || !!mark;
  const px = pinPx(size, badge);
  const Icon = icon ? ICONS[icon] : null;
  const look = confidence === "confirmed" ? `${solid[tone]} shadow-[0_0_0_2px_var(--color-canvas)]` : `bg-surface border-2 ${confidence === "probable" ? "border-dashed" : "border-dotted"} ${line[tone]}`;
  const body = (
    <button
      type="button"
      aria-label={label || undefined}
      aria-pressed={on}
      onClick={(e) => {
        e.stopPropagation();
        onPick();
      }}
      className="silo-pin group grid cursor-pointer place-items-center rounded-full"
      style={{ width: Math.max(px, PIN_HIT), height: Math.max(px, PIN_HIT) }}
    >
      <span
        className={`grid place-items-center rounded-full font-mono leading-none font-semibold transition-transform duration-[160ms] ease-quiet group-hover:scale-110 motion-reduce:transition-none ${look} ${on ? "scale-110 outline-2 outline-offset-2 outline-ink" : ""}`}
        style={{ width: px, height: px, fontSize: Math.round(px * (mark.length > 2 ? 0.34 : mark.length > 1 ? 0.42 : 0.5)) }}
      >
        {mark || !Icon ? mark : <Icon size={Math.round(px * 0.58)} strokeWidth={2.1} />}
      </span>
    </button>
  );
  return label ? <Tip content={<span className="text-meta">{label}</span>}>{body}</Tip> : body;
}
