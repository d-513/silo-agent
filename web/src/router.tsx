import { createRootRoute, createRoute, createRouter, lazyRouteComponent, Outlet, redirect } from "@tanstack/react-router";
import { FIRST_SECTION, OLD_KIND_PAGES, isModelPage, isSection } from "./admin/sections";
import { getSession, onSession, takeLanding } from "./auth";
import { history } from "./history";
import { BotPage } from "./bot/BotPage";
import {
  AgentRoute,
  ArtifactDetailRoute,
  ArtifactsRoute,
  AuditRoute,
  AutomationNewRoute,
  AutomationRoute,
  AutomationsLayout,
  AutomationsRoute,
  ChannelAddRoute,
  ChannelNewRoute,
  ChannelRoute,
  ChannelSetupRoute,
  ChannelsRoute,
  ChatLayout,
  ContainerRoute,
  DashboardRoute,
  FeedRoute,
  KnowledgeRoute,
  MemoriesRoute,
  RunsRoute,
  RulesRoute,
  RunRoute,
  ScrollLayout,
  SecretsRoute,
  PeopleRoute,
  SettingsRoute,
  TunnelsRoute,
} from "./bot/routes";
import { SettingsLayout } from "./bot/SectionTabs";
import type { Tab } from "./bot/tabs";
import { Snag } from "./ErrorBoundary";
import { InvitePage } from "./InvitePage";
import { NewBotPage } from "./NewBotPage";
import { PaneFallback } from "./PaneFallback";
import { AccountRoute, Shell } from "./Shell";
import { SignIn } from "./SignIn";
import { JoinPage } from "./space/JoinPage";
import { SpaceInvitePage, SpacePeople, SpaceRemovePage } from "./space/People";
import { NewSpacePage, SpaceRedirect, SpaceSettingsPage } from "./space/SpacePages";
import { SpaceIndex, SpaceLayout } from "./space/Workspace";

// router.tsx is every URL the app answers, in one tree. A page is a route here
// or it does not exist: nothing parses a path by hand, and every Link and
// navigate() is checked against this file by the compiler.
//
//   /signin
//   /invite/$token                 an admin's invite or password-reset link (signed out)
//   /join/$token                   a Workspace's invite link
//   /share/$label                  a public shared widget (signed out)
//   _authed                        the sidebar; signed out goes to /signin
//     /  /new  /skills             to the current Workspace's first Bot, New Bot, Skills
//     /w/new                       a new Workspace
//     /w/$spaceId/new              New Bot in a Workspace
//     /w/$spaceId                  the Workspace's settings (opens its first tab):
//       connectors  skills  drives[/new[/$template]|/$driveId]  people[/invite|/$userId]  rules  activity  settings
//     /w/$spaceId/rooms/new        a new room in a Workspace
//     /rooms/$roomId               a room: several Bots and people in one conversation
//     /account
//     /admin                       admins only: one tab per page
//       settings/$section          Settings and its categories
//       settings/models[/$page]    Models: its jobs (the model map), and its pages: providers allowed
//       users[/invite|/$userId]
//       connectors[/new|/$id]  skills  drives  audit  siloos (on SiloOS)  debug
//     /bots/$botId                 BotPage: the tab bar, the right rail, what survives a page change
//       _chat                      the conversations (the tabs) and the pages beside them (the rail)
//         run[/new|/$chatId[/agent/$agentId]]  dashboard  automations[/new|/$id]  artifacts  memories  knowledge  feed  runs
//       channels[/new[/$adapter]|/$channelId[/setup]]
//       _settings                  Settings and its tabs
//         settings  people  rules  secrets  tunnels  container  audit
//       files desktop console changes mail   a right-rail pane as a page of its own
//
// `staticData.tab` is the page a route lights (a sub-page lights its parent's).

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
  interface StaticDataRouteOption {
    tab?: Tab;
    // /run/new: an empty chat that exists only once a message is sent.
    fresh?: boolean;
  }
}

const root = createRootRoute({ component: Outlet });

// The page a session ended on, as a redirect target. Only a plain path on this
// site is accepted; anything else goes home.
function backTo(from: string | undefined) {
  if (!from || !from.startsWith("/") || from.startsWith("//") || from.includes("\\") || from.startsWith("/signin")) return { to: "/" as const };
  const u = new URL(from, window.location.origin);
  return { to: u.pathname, search: Object.fromEntries(u.searchParams) } as unknown as { to: "/" };
}

const signin = createRoute({
  getParentRoute: () => root,
  path: "signin",
  // `from` is where to return after signing in; `next` is a private tunnel's
  // handoff (signinNext.ts), read by the page itself; `error` is why an OIDC
  // round trip came back empty-handed (signinFlow.ts).
  validateSearch: (s: Record<string, unknown>): { from?: string; next?: string; error?: string } => ({
    ...(typeof s.from === "string" ? { from: s.from } : {}),
    ...(typeof s.next === "string" ? { next: s.next } : {}),
    ...(typeof s.error === "string" ? { error: s.error } : {}),
  }),
  beforeLoad: ({ search }) => {
    if (getSession()) throw redirect(takeLanding() === "/admin" ? { to: "/admin" } : backTo(search.from));
  },
  component: SignIn,
});

// Open to anyone holding the link, signed in or not: accepting it signs in as
// the invited account.
const invite = createRoute({ getParentRoute: () => root, path: "invite/$token", component: InvitePage });

// A Workspace's invite link: signed in it joins, signed out it signs in (or
// makes an account, when the operator allows) and comes back.
const join = createRoute({ getParentRoute: () => root, path: "join/$token", component: JoinPage });

// A public shared widget link: renders the widget directly without signing in.
const share = createRoute({ getParentRoute: () => root, path: "share/$label", component: lazyRouteComponent(() => import("./SharePage"), "SharePage") });

const authed = createRoute({
  getParentRoute: () => root,
  id: "_authed",
  beforeLoad: ({ location }) => {
    if (!getSession()) throw redirect({ to: "/signin", search: location.href === "/" ? {} : { from: location.href } });
  },
  component: Shell,
});

const home = createRoute({ getParentRoute: () => authed, path: "/", component: () => <SpaceRedirect to="home" /> });
const newBot = createRoute({ getParentRoute: () => authed, path: "new", component: () => <SpaceRedirect to="new" /> });
const newSpace = createRoute({ getParentRoute: () => authed, path: "w/new", component: NewSpacePage });
const spaceNewBot = createRoute({ getParentRoute: () => authed, path: "w/$spaceId/new", component: NewBotPage });
const skills = createRoute({ getParentRoute: () => authed, path: "skills", component: () => <SpaceRedirect to="skills" /> });
const space = createRoute({ getParentRoute: () => authed, path: "w/$spaceId", component: SpaceLayout });
const spaceIndex = createRoute({ getParentRoute: () => space, path: "/", component: SpaceIndex });
const spaceConnectors = createRoute({ getParentRoute: () => space, path: "connectors", component: lazyRouteComponent(() => import("./connectors/SpaceConnectors"), "SpaceConnectors") });
const spaceSkills = createRoute({ getParentRoute: () => space, path: "skills", component: lazyRouteComponent(() => import("./Skills"), "SpaceSkills") });
const spaceDrives = createRoute({ getParentRoute: () => space, path: "drives", component: Outlet });
const spaceDrivesIndex = createRoute({ getParentRoute: () => spaceDrives, path: "/", component: lazyRouteComponent(() => import("./drives/SpaceDrives"), "SpaceDrives") });
const spaceDriveNew = createRoute({ getParentRoute: () => spaceDrives, path: "new", component: lazyRouteComponent(() => import("./drives/SpaceDrives"), "SpaceDriveNew") });
const spaceDriveAdd = createRoute({ getParentRoute: () => spaceDrives, path: "new/$template", component: lazyRouteComponent(() => import("./drives/SpaceDrives"), "SpaceDriveAdd") });
const spaceDrive = createRoute({ getParentRoute: () => spaceDrives, path: "$driveId", component: lazyRouteComponent(() => import("./drives/SpaceDrives"), "SpaceDriveEdit") });
const spacePeople = createRoute({ getParentRoute: () => space, path: "people", component: Outlet });
const spacePeopleIndex = createRoute({ getParentRoute: () => spacePeople, path: "/", component: SpacePeople });
const spaceInvite = createRoute({ getParentRoute: () => spacePeople, path: "invite", component: SpaceInvitePage });
const spacePerson = createRoute({ getParentRoute: () => spacePeople, path: "$userId", component: SpaceRemovePage });
const spaceRules = createRoute({ getParentRoute: () => space, path: "rules", component: lazyRouteComponent(() => import("./space/SpaceRules"), "SpaceRules") });
const spaceActivity = createRoute({ getParentRoute: () => space, path: "activity", component: lazyRouteComponent(() => import("./space/Activity"), "SpaceActivityPage") });
const spaceSettings = createRoute({ getParentRoute: () => space, path: "settings", component: SpaceSettingsPage });
const account = createRoute({ getParentRoute: () => authed, path: "account", component: AccountRoute });
const newRoom = createRoute({ getParentRoute: () => authed, path: "w/$spaceId/rooms/new", component: lazyRouteComponent(() => import("./room/NewRoomPage"), "NewRoomPage") });
const roomPage = createRoute({ getParentRoute: () => authed, path: "rooms/$roomId", component: lazyRouteComponent(() => import("./room/RoomPage"), "RoomPage") });

// Everything under /admin is one chunk, loaded the first time an admin opens it.
const adminPage = (
  name: "AdminLayout" | "AdminSettings" | "SettingsSection" | "ModelMapPage" | "ModelsPage" | "AdminAudit" | "AdminSkills" | "AdminDrives" | "AdminContainers" | "SiloOSPage" | "AdminDebug" | "CatalogList" | "LibraryForm" | "UsersList" | "UserPage" | "InviteUser",
) =>
  lazyRouteComponent(() => import("./AdminApp"), name);

const admin = createRoute({
  getParentRoute: () => authed,
  path: "admin",
  beforeLoad: () => {
    if (!getSession()?.admin) throw redirect({ to: "/" });
  },
  component: adminPage("AdminLayout"),
});
const adminIndex = createRoute({
  getParentRoute: () => admin,
  path: "/",
  beforeLoad: () => {
    throw redirect({ to: "/admin/settings", replace: true });
  },
});
// Settings is a layout: its categories are pages under it (admin/sections.ts).
const adminSettings = createRoute({ getParentRoute: () => admin, path: "settings", component: adminPage("AdminSettings") });
const toFirstSection = () => {
  throw redirect({ to: "/admin/settings/$section", params: { section: FIRST_SECTION }, replace: true });
};
const adminSettingsIndex = createRoute({ getParentRoute: () => adminSettings, path: "/", beforeLoad: toFirstSection });
const adminSettingsSection = createRoute({
  getParentRoute: () => adminSettings,
  path: "$section",
  beforeLoad: ({ params }) => {
    // Providers was a category of its own; it is under Models now.
    if (isModelPage(params.section)) throw redirect({ to: "/admin/settings/models/$page", params: { page: params.section }, replace: true });
    if (!isSection(params.section)) toFirstSection();
  },
  component: adminPage("SettingsSection"),
});
// Models opens on its jobs (the map); Providers and Allowed models are under it.
const adminModels = createRoute({ getParentRoute: () => adminSettings, path: "models" });
const adminModelsIndex = createRoute({ getParentRoute: () => adminModels, path: "/", component: adminPage("ModelMapPage") });
const adminModelsPage = createRoute({
  getParentRoute: () => adminModels,
  path: "$page",
  // provider opens one provider on the Providers page (the map's press);
  // kind is the allowlist Allowed models shows.
  validateSearch: (s: Record<string, unknown>): { provider?: string; kind?: string } => ({
    ...(typeof s.provider === "string" && s.provider ? { provider: s.provider } : {}),
    ...(typeof s.kind === "string" && s.kind ? { kind: s.kind } : {}),
  }),
  beforeLoad: ({ params }) => {
    // A page per kind stood here once: each is that kind's allowlist now,
    // and Voice is a category of Settings.
    const kind = OLD_KIND_PAGES[params.page];
    if (kind) throw redirect({ to: "/admin/settings/models/$page", params: { page: "allowed" }, search: { kind }, replace: true });
    if (params.page === "voice") throw redirect({ to: "/admin/settings/$section", params: { section: "voice" }, replace: true });
    if (!isModelPage(params.page)) throw redirect({ to: "/admin/settings/models", replace: true });
  },
  component: adminPage("ModelsPage"),
});
const adminUsers = createRoute({ getParentRoute: () => admin, path: "users", component: adminPage("UsersList") });
const adminUserInvite = createRoute({ getParentRoute: () => admin, path: "users/invite", component: adminPage("InviteUser") });
const adminUser = createRoute({ getParentRoute: () => admin, path: "users/$userId", component: adminPage("UserPage") });
const adminConnectors = createRoute({ getParentRoute: () => admin, path: "connectors", component: adminPage("CatalogList") });
const adminConnectorNew = createRoute({ getParentRoute: () => admin, path: "connectors/new", component: adminPage("LibraryForm") });
const adminConnector = createRoute({ getParentRoute: () => admin, path: "connectors/$connectorId", component: adminPage("LibraryForm") });
const adminSkills = createRoute({ getParentRoute: () => admin, path: "skills", component: adminPage("AdminSkills") });
// Search & Extract was a tab of its own; it is a Settings category now.
const adminSearch = createRoute({
  getParentRoute: () => admin,
  path: "search-extract",
  beforeLoad: () => {
    throw redirect({ to: "/admin/settings/$section", params: { section: "search" }, replace: true });
  },
});
const adminDrives = createRoute({ getParentRoute: () => admin, path: "drives", component: adminPage("AdminDrives") });
const adminContainers = createRoute({ getParentRoute: () => admin, path: "containers", component: adminPage("AdminContainers") });
const adminAudit = createRoute({ getParentRoute: () => admin, path: "audit", component: adminPage("AdminAudit") });
const adminSiloOS = createRoute({ getParentRoute: () => admin, path: "siloos", component: adminPage("SiloOSPage") });
const adminDebug = createRoute({ getParentRoute: () => admin, path: "debug", component: adminPage("AdminDebug") });
const adminElse = createRoute({
  getParentRoute: () => admin,
  path: "$",
  beforeLoad: () => {
    throw redirect({ to: "/" });
  },
});

const bot = createRoute({ getParentRoute: () => authed, path: "bots/$botId", component: BotPage });
const toChat = ({ params }: { params: { botId: string } }) => {
  throw redirect({ to: "/bots/$botId/run", params: { botId: params.botId }, replace: true });
};
const botIndex = createRoute({ getParentRoute: () => bot, path: "/", beforeLoad: toChat });
// A page that does not exist opens the chat.
const botElse = createRoute({ getParentRoute: () => bot, path: "$", beforeLoad: toChat });

const chat = createRoute({ getParentRoute: () => bot, id: "_chat", component: ChatLayout });
const run = createRoute({ getParentRoute: () => chat, path: "run", staticData: { tab: "run" }, component: RunRoute });
const runNew = createRoute({ getParentRoute: () => chat, path: "run/new", staticData: { tab: "run", fresh: true }, component: RunRoute });
const runChat = createRoute({ getParentRoute: () => chat, path: "run/$chatId", staticData: { tab: "run" }, component: RunRoute });
const runAgent = createRoute({ getParentRoute: () => chat, path: "run/$chatId/agent/$agentId", staticData: { tab: "run" }, component: AgentRoute });
const dashboard = createRoute({ getParentRoute: () => chat, path: "dashboard", staticData: { tab: "dashboard" }, component: DashboardRoute });
const automations = createRoute({ getParentRoute: () => chat, path: "automations", staticData: { tab: "automations" }, component: AutomationsLayout });
const automationsIndex = createRoute({ getParentRoute: () => automations, path: "/", component: AutomationsRoute });
const automationNew = createRoute({ getParentRoute: () => automations, path: "new", component: AutomationNewRoute });
const automation = createRoute({ getParentRoute: () => automations, path: "$automationId", component: AutomationRoute });
const artifacts = createRoute({ getParentRoute: () => chat, path: "artifacts", staticData: { tab: "artifacts" }, component: ArtifactsRoute });
const artifactDetail = createRoute({
  getParentRoute: () => chat,
  path: "artifacts/$artifactId",
  staticData: { tab: "artifacts" },
  validateSearch: (s: Record<string, unknown>): { v?: number } => {
    const n = typeof s.v === "number" ? s.v : typeof s.v === "string" ? Number(s.v) : NaN;
    return Number.isInteger(n) && n > 0 ? { v: n } : {};
  },
  component: ArtifactDetailRoute,
});
const memories = createRoute({ getParentRoute: () => chat, path: "memories", staticData: { tab: "memories" }, component: MemoriesRoute });
const knowledge = createRoute({ getParentRoute: () => chat, path: "knowledge", staticData: { tab: "knowledge" }, component: KnowledgeRoute });
const feed = createRoute({ getParentRoute: () => chat, path: "feed", staticData: { tab: "feed" }, component: FeedRoute });
const runs = createRoute({ getParentRoute: () => chat, path: "runs", staticData: { tab: "runs" }, component: RunsRoute });

// The panes render nothing here: BotPage shows the same pane docked beside the
// chat or, on these routes, as the page, and keeps it mounted (hidden) once
// opened, so its connection survives a trip elsewhere. Mail is one of them: it
// has no worker socket, but the address and the messages still live here.
const desktop = createRoute({ getParentRoute: () => bot, path: "desktop", staticData: { tab: "desktop" } });
const consoleTab = createRoute({ getParentRoute: () => bot, path: "console", staticData: { tab: "console" } });
const changes = createRoute({ getParentRoute: () => bot, path: "changes", staticData: { tab: "changes" } });
const mail = createRoute({ getParentRoute: () => bot, path: "mail", staticData: { tab: "mail" } });
const files = createRoute({
  getParentRoute: () => bot,
  path: "files",
  staticData: { tab: "files" },
  // ?open=drives/work lands the tree in that folder (Drives → Open in Files).
  validateSearch: (s: Record<string, unknown>): { open?: string } => (typeof s.open === "string" ? { open: s.open } : {}),
});

const settingsSection = createRoute({ getParentRoute: () => bot, id: "_settings", component: SettingsLayout });
const channels = createRoute({ getParentRoute: () => bot, path: "channels", staticData: { tab: "channels" }, component: ScrollLayout });
const channelsIndex = createRoute({ getParentRoute: () => channels, path: "/", component: ChannelsRoute });
const channelNew = createRoute({ getParentRoute: () => channels, path: "new", component: ChannelNewRoute });
const channelAdd = createRoute({ getParentRoute: () => channels, path: "new/$adapter", component: ChannelAddRoute });
const channel = createRoute({ getParentRoute: () => channels, path: "$channelId", component: ChannelRoute });
const channelSetup = createRoute({ getParentRoute: () => channels, path: "$channelId/setup", component: ChannelSetupRoute });
const tunnels = createRoute({ getParentRoute: () => settingsSection, path: "tunnels", staticData: { tab: "tunnels" }, component: TunnelsRoute });
const secrets = createRoute({ getParentRoute: () => settingsSection, path: "secrets", staticData: { tab: "secrets" }, component: SecretsRoute });
const rules = createRoute({ getParentRoute: () => settingsSection, path: "rules", staticData: { tab: "rules" }, component: RulesRoute });
const container = createRoute({ getParentRoute: () => settingsSection, path: "container", staticData: { tab: "container" }, component: ContainerRoute });
const settings = createRoute({ getParentRoute: () => settingsSection, path: "settings", staticData: { tab: "settings" }, component: SettingsRoute });
const botPeople = createRoute({ getParentRoute: () => settingsSection, path: "people", staticData: { tab: "people" }, component: PeopleRoute });
const botAudit = createRoute({ getParentRoute: () => settingsSection, path: "audit", staticData: { tab: "audit" }, component: AuditRoute });

// Any other address goes home (and from there to Sign in when signed out).
const elsewhere = createRoute({
  getParentRoute: () => root,
  path: "$",
  beforeLoad: () => {
    throw redirect({ to: "/" });
  },
});

const routeTree = root.addChildren([
  signin,
  invite,
  join,
  share,
  authed.addChildren([
    home,
    newBot,
    newSpace,
    spaceNewBot,
    newRoom,
    roomPage,
    skills,
    space.addChildren([
      spaceIndex,
      spaceConnectors,
      spaceSkills,
      spaceDrives.addChildren([spaceDrivesIndex, spaceDriveNew, spaceDriveAdd, spaceDrive]),
      spacePeople.addChildren([spacePeopleIndex, spaceInvite, spacePerson]),
      spaceRules,
      spaceActivity,
      spaceSettings,
    ]),
    account,
    admin.addChildren([adminIndex, adminSettings.addChildren([adminSettingsIndex, adminModels.addChildren([adminModelsIndex, adminModelsPage]), adminSettingsSection]), adminUsers, adminUserInvite, adminUser, adminConnectors, adminConnectorNew, adminConnector, adminSkills, adminSearch, adminDrives, adminContainers, adminAudit, adminSiloOS, adminDebug, adminElse]),
    bot.addChildren([
      botIndex,
      chat.addChildren([run, runNew, runChat, runAgent, dashboard, automations.addChildren([automationsIndex, automationNew, automation]), artifacts, artifactDetail, memories, knowledge, feed, runs]),
      channels.addChildren([channelsIndex, channelNew, channelAdd, channel, channelSetup]),
      settingsSection.addChildren([settings, botPeople, rules, secrets, tunnels, container, botAudit]),
      files,
      desktop,
      consoleTab,
      changes,
      mail,
      botElse,
    ]),
  ]),
  elsewhere,
]);

export const router = createRouter({
  routeTree,
  history,
  // A render crash stays inside the page that threw; the rail and every other
  // page stay usable, and navigating away clears it.
  defaultErrorComponent: ({ error, reset }) => <Snag error={error} onRetry={reset} />,
  defaultPendingComponent: PaneFallback,
});

// Signing in or out re-runs the guards above: out lands on /signin, in lands
// back on the page the session ended on.
onSession(() => void router.invalidate());
