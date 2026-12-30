import { SMBSource } from "./SMBSource";
import { Video } from "./Video";
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AppShell,
  Burger,
  Drawer,
  Group,
  NavLink,
  Notification,
  ScrollArea,
  Stack,
  Text,
  Tooltip,
  ActionIcon,
} from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { IconVideo, IconFiles, IconAlarm, IconHourglass, IconBluetooth, IconCode, IconLayoutDashboard, IconLogout, IconPhone, IconSpeakerphone, IconVoice } from "@tabler/icons-react";
import { OpenClawIcon } from "./OpenClawIcon";
import { OpenClaw } from "./OpenClaw";
import { Alarms } from "./Alarms";
import { Broadcast } from "./Broadcast";
import { Call } from "./Call";
import { Developer } from "./Developer";
import { api, follow, SignedOut, type Description, type Device, type Domain, type State } from "./api";
import { Events, type Seen } from "./Events";
import { Heart } from "./Heart";
import { IPTVCategories } from "./IPTVCategories";
import { Logo } from "./Logo";
import { notifications } from "./notify";
import { Overview } from "./Overview";
import { Search, SearchButton, type Place } from "./Search";
import { sections, tiers, type Group as SettingsGroup } from "./sections";
import { Settings } from "./Settings";
import { SettingsLink } from "./SettingsLink";
import { Speakers } from "./Speakers";
import { Theme } from "./Theme";
import { Files } from "./Files";
import { Voices } from "./Voices";
import { Wifi } from "./Wifi";
import { Updates } from "./Updates";
import { Restart, restartButton } from "./Restart";
import { RestartButton } from "./RestartButton";
import { Timers } from "./Timers";
import { Launcher } from "./Launcher";
import { SoundButtons } from "./SoundButtons";

const restartEvery = 15_000;

const seenMost = 500;
const overview = "overview";
const alarms = "alarms";
const timers = "timers";
const calls = "call";
const broadcast = "broadcast";
const voices = "voices";
const voiceTier = "settings.tier.voice";
const speakers = "speakers";
const developer = "developer";

export const appPages = [
  { slug: "video", label: "Video", icon: IconVideo },
  { slug: "files", label: "Files", icon: IconFiles },
  { slug: "openclaw", label: "OpenClaw", icon: OpenClawIcon },
  { slug: alarms, label: "Alarms", icon: IconAlarm },
  { slug: timers, label: "Timers", icon: IconHourglass },
  { slug: speakers, label: "Bluetooth speakers", icon: IconBluetooth },
  { slug: calls, label: "Call", icon: IconPhone },
  { slug: broadcast, label: "Broadcast", icon: IconSpeakerphone },
  { slug: voices, label: "Voice match", icon: IconVoice },
];

function page(): string {
  return location.hash.replace(/^#/, "") || overview;
}

export function Shell({ device, onOut }: { device: Device; onOut: () => void }) {
  const [opened, { toggle, close }] = useDisclosure();
  const [eventsOpen, events] = useDisclosure();
  const [domains, setDomains] = useState<Domain[]>([]);
  const [entities, setEntities] = useState<Description[]>([]);
  const [states, setStates] = useState<Map<string, State["state"]>>(new Map());
  const [open, setOpen] = useState(page);
  const [focus, setFocus] = useState("");
  const [live, setLive] = useState(false);
  const [seen, setSeen] = useState<Seen[]>([]);
  const [beat, setBeat] = useState(0);
  const [unseen, setUnseen] = useState(0);
  const [paused, setPaused] = useState(false);
  const [error, setError] = useState("");
  const pausedRef = useRef(paused);
  pausedRef.current = paused;
  const eventsOpenRef = useRef(eventsOpen);
  eventsOpenRef.current = eventsOpen;

  const signedOut = useCallback(
    (e: unknown) => {
      if (e instanceof SignedOut) onOut();
      else throw e;
    },
    [onOut],
  );

  const reloadSettings = useCallback(() => {
    api.settings().then(setDomains).catch(signedOut);
  }, [signedOut]);
  useEffect(() => {
    reloadSettings();
    api.entities().then(setEntities).catch(signedOut);
  }, [reloadSettings, signedOut]);

  useEffect(() => notifications.listen(setError), []);

  useEffect(() => {
    const onHash = () => setOpen(page());
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  const go = useCallback(
    (slug: string, target = "") => {
      if (location.hash.replace(/^#/, "") !== slug) location.hash = slug;
      setOpen(slug);
      setFocus(target);
      close();
      window.setTimeout(() => {
        const el =
          target &&
          (document.getElementById(target) ??
            document.getElementById(`f-${target}`) ??
            document.getElementById(`e-${target}`));
        if (el) el.scrollIntoView({ block: "center", behavior: "smooth" });
        else window.scrollTo({ top: 0 });
      }, 60);
    },
    [close],
  );

  const byID = useMemo(() => {
    const m = new Map<string, { domain: string; name: string }>();
    for (const d of domains) for (const f of d.fields) m.set(f.id, { domain: d.domain, name: f.name });
    return m;
  }, [domains]);
  const adopted = useMemo(() => {
    const f = domains.find((d) => d.domain === "api")?.fields.find((x) => x.name === "adopted");
    return f ? f.value === "on" : undefined;
  }, [domains]);
  const byIDRef = useRef(byID);
  byIDRef.current = byID;

  const refresh = useCallback(
    (domain: string, name: string) => {
      api
        .field(domain, name)
        .then((f) =>
          setDomains((all) =>
            all.map((d) =>
              d.domain !== domain ? d : { ...d, fields: d.fields.map((x) => (x.name === name ? f : x)) },
            ),
          ),
        )
        .catch(signedOut);
    },
    [signedOut],
  );

  useEffect(
    () =>
      follow((s, snapshot) => {
        setStates((m) => new Map(m).set(s.id, s.state));
        if (snapshot) return;
        setBeat((n) => n + 1);
        if (!pausedRef.current) {
          setSeen((all) => [{ at: new Date(), id: s.id, state: s.state }, ...all].slice(0, seenMost));
          if (!eventsOpenRef.current) setUnseen((n) => n + 1);
        }
        const hit = byIDRef.current.get(s.id);
        if (hit) refresh(hit.domain, hit.name);
      }, setLive),
    [refresh],
  );

  const [restartNeeded, setRestartNeeded] = useState(false);
  const checkRestart = useCallback(() => {
    if (!device.restart) return;
    api.restartState().then((r) => setRestartNeeded(r.needed), signedOut);
  }, [device.restart, signedOut]);
  useEffect(() => {
    checkRestart();
    const t = window.setInterval(checkRestart, restartEvery);
    return () => window.clearInterval(t);
  }, [checkRestart]);

  const all = useMemo(() => sections(domains, device.pages ?? []), [domains]);
  const dockIDs = useMemo(() => {
    const raw = domains.find((d) => d.domain === "apps")?.fields.find((f) => f.name === "dock")?.value ?? "";
    return raw.split(",").map((s) => s.trim()).filter(Boolean);
  }, [domains]);
  const headed = useMemo(() => {
    const out = tiers(all);
    if (!out.some((t) => t.key === voiceTier)) out.push({ key: voiceTier, label: "Voice", sections: [] });
    return out;
  }, [all]);
  const canRestart = entities.some((e) => e.id === restartButton && e.kind === "button");
  const current = all.find((s) => s.slug === open);
  const apps = appPages.filter((a) => device.pages?.includes(a.slug) || (a.slug === speakers && device.speakers));
  const app = apps.find((a) => a.slug === open)?.slug;
  const voiceMatch = apps.find((a) => a.slug === voices);
  const iptvGroup = (g: SettingsGroup) => g.entries.some((e) => e.domain === "iptv");
  const places = useMemo<Place[]>(() => {
    const at = (slug: string) => all.find((s) => s.slug === slug);
    const out: Place[] = [];
    const add = (slug: string, ids: [string, string, string[]?][]) => {
      const s = at(slug);
      if (s) for (const [id, label, keywords] of ids) out.push({ id, label, where: s.title, slug, icon: s.icon, keywords });
    };
    if (device.wifi) add("network", [["b-wifi", "Wi-Fi networks", ["wifi", "ssid", "wireless"]]]);
    if (device.firmware) add("system", [["b-updates", "Software update", ["firmware", "version", "upgrade"]]]);
    if (canRestart) add("system", [["b-restart", "Restart", ["reboot"]]]);
    const iptv = all.find((s) => s.groups.some(iptvGroup));
    if (device.iptv && iptv)
      add(iptv.slug, [
        ["b-iptv-categories", "Live TV categories", ["iptv", "channels"]],
        ["b-iptv-favorites", "IPTV favorites", ["iptv", "channels", "starred"]],
      ]);
    if (device.app_groups)
      add("appsections", [
        ["b-app-groups", "App groups", ["sections", "apps screen"]],
        ["b-dock", "Dock", ["apps"]],
      ]);
    const dev = { where: "Developer", slug: developer, icon: IconCode };
    out.push(
      { id: "b-downloads", label: "Downloads", keywords: ["log", "diagnostics"], ...dev },
      { id: "b-debug-logging", label: "Debug logging", keywords: ["log level"], ...dev },
      { id: "b-settings-transfer", label: "Settings export and import", keywords: ["backup", "restore"], ...dev },
      { id: "b-run", label: "Run an action", keywords: ["actions", "buttons"], ...dev },
      {
        id: "b-not-in-home-assistant",
        label: "Not in Home Assistant yet",
        where: "Overview",
        slug: overview,
        icon: IconLayoutDashboard,
        keywords: ["entities", "missing"],
      },
    );
    return out;
  }, [all, device, canRestart]);

  const change = async (domain: string, name: string, value: string) => {
    try {
      await api.change(domain, name, value);
      refresh(domain, name);
      checkRestart();
    } catch (e) {
      signedOut(e);
    }
  };

  const signOut = () => api.logout().finally(onOut);

  const showEvents = () => {
    setUnseen(0);
    events.open();
  };

  return (
    <AppShell
      header={{ height: 56 }}
      navbar={{ width: 248, breakpoint: "sm", collapsed: { mobile: !opened } }}
      padding="lg"
    >
      <AppShell.Header>
        <Group h="100%" px="md" justify="space-between" wrap="nowrap" gap="sm">
          <Group gap="sm" wrap="nowrap" style={{ minWidth: 0 }}>
            <Burger opened={opened} onClick={toggle} hiddenFrom="sm" size="sm" />
            <Logo h={24} />
            <Text fw={600} truncate>
              {device.name}
            </Text>
          </Group>
          <Group gap="xs" wrap="nowrap">
            <SearchButton />
            {device.restart && <RestartButton needed={restartNeeded} />}
            <Heart live={live} beat={beat} unseen={unseen} onClick={showEvents} />
            <Theme />
            <Tooltip label="Sign out">
              <ActionIcon variant="default" size={32} onClick={signOut} aria-label="Sign out">
                <IconLogout size={16} />
              </ActionIcon>
            </Tooltip>
          </Group>
        </Group>
      </AppShell.Header>

      <AppShell.Navbar p="xs">
        <AppShell.Section grow component={ScrollArea} scrollbars="y">
          <Stack gap={2}>
            <NavLink
              label="Overview"
              leftSection={<IconLayoutDashboard size={18} stroke={1.6} />}
              active={!current && !app && open !== developer}
              onClick={() => go(overview)}
            />
            {apps.filter((a) => a.slug !== voices).map((a) => (
              <NavLink
                key={a.slug}
                label={a.label}
                leftSection={<a.icon size={18} stroke={1.6} />}
                active={open === a.slug}
                onClick={() => go(a.slug)}
              />
            ))}
            {headed.map((t) => (
              <Fragment key={t.key}>
                <Text size="xs" fw={700} c="dimmed" tt="uppercase" lts={0.6} px="sm" pt="md" pb={4}>
                  {t.label}
                </Text>
                {t.sections.map((s) => (
                  <SettingsLink key={s.key} section={s} active={current?.key === s.key} go={go} />
                ))}
                {t.key === voiceTier && voiceMatch && (
                  <NavLink
                    label={voiceMatch.label}
                    leftSection={<voiceMatch.icon size={18} stroke={1.6} />}
                    active={open === voiceMatch.slug}
                    onClick={() => go(voiceMatch.slug)}
                  />
                )}
              </Fragment>
            ))}
            <Text size="xs" fw={700} c="dimmed" tt="uppercase" lts={0.6} px="sm" pt="md" pb={4}>
              Developer
            </Text>
            <NavLink
              label="Developer tools"
              leftSection={<IconCode size={18} stroke={1.6} />}
              active={open === developer}
              onClick={() => go(developer)}
            />
          </Stack>
        </AppShell.Section>
      </AppShell.Navbar>

      <AppShell.Main>
        {current?.slug === "appsections" && device.app_groups ? (
          <Launcher section={current} focus={focus} change={change} dock={dockIDs} onSaved={reloadSettings} />
        ) : current ? (
          <Settings
            microphoneTest={device.pages?.includes("microphone-test")}
            section={current}
            focus={focus}
            change={change}
            services={{ smb: <SMBSource /> }}
            restartNeeded={restartNeeded}
            extras={(domain, field) =>
              field.sound ? (
                <SoundButtons
                  src={api.soundURL(domain, field.name, field.value)}
                  device={() => api.playSound(domain, field.name)}
                />
              ) : null
            }
            after={(g) => (device.iptv && iptvGroup(g) ? <IPTVCategories onSignedOut={signedOut} /> : null)}
            holds={(g) => (device.iptv && iptvGroup(g) ? ["b-iptv-categories", "b-iptv-favorites"] : [])}
            extra={
              current.slug === "network" && device.wifi ? (
                <Wifi name={device.name} />
              ) : current.slug === "system" && (device.firmware || canRestart) ? (
                <Stack gap="lg">
                  {device.firmware && <Updates />}
                  {canRestart && <Restart />}
                </Stack>
              ) : undefined
            }
          />
        ) : app === "video" ? (
          <Video />
        ) : app === "files" ? (
          <Files onSignedOut={signedOut} />
        ) : app === "openclaw" ? (
          <OpenClaw onSignedOut={signedOut} />
        ) : app === alarms ? (
          <Alarms onSignedOut={signedOut} tones={device.tones} />
        ) : app === timers ? (
          <Timers onSignedOut={signedOut} />
        ) : app === speakers ? (
          <Speakers onSignedOut={signedOut} />
        ) : app === calls ? (
          <Call device={device} onSignedOut={signedOut} />
        ) : app === broadcast ? (
          <Broadcast device={device} onSignedOut={signedOut} />
        ) : app === voices ? (
          <Voices onSignedOut={signedOut} />
        ) : open === developer ? (
          <Developer
            name={device.name}
            logging={device.logging}
            entities={entities}
            states={states}
            focus={focus}
            onSignedOut={signedOut}
          />
        ) : (
          <Overview device={device} entities={entities} states={states} adopted={adopted} go={go} />
        )}
        {error && (
          <Notification
            color="red"
            onClose={() => setError("")}
            style={{ position: "fixed", bottom: 16, right: 16, maxWidth: 360, zIndex: 300 }}
          >
            {error}
          </Notification>
        )}
      </AppShell.Main>

      <Drawer
        opened={eventsOpen}
        onClose={events.close}
        position="right"
        size="lg"
        title={<Text fw={600}>Events</Text>}
        styles={{ body: { height: "calc(100% - 60px)" } }}
      >
        <Events seen={seen} paused={paused} setPaused={setPaused} clear={() => setSeen([])} />
      </Drawer>

      <Search sections={all} places={places} entities={entities} states={states} apps={apps} go={go} />
    </AppShell>
  );
}
