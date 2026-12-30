import { useCallback, useEffect, useState } from "react";
import { ActionIcon, Badge, Collapse, Divider, Group, Loader, Paper, Stack, Switch, Text, TextInput } from "@mantine/core";
import {
  IconArrowDown,
  IconArrowUp,
  IconChevronDown,
  IconChevronRight,
  IconSearch,
  IconStar,
  IconStarFilled,
} from "@tabler/icons-react";
import { api, SignedOut, type IPTVChannel, type IPTVNode } from "./api";
import { moved } from "./AppGroups";
import { notifications } from "./notify";

const typing = 300;

function matching(n: IPTVNode, want: string): IPTVNode | null {
  if (!want || n.label.toLowerCase().includes(want)) return n;
  const children = (n.children ?? []).map((c) => matching(c, want)).filter((c): c is IPTVNode => c !== null);
  return children.length > 0 ? { ...n, children } : null;
}

export function IPTVCategories({ onSignedOut }: { onSignedOut: (e: unknown) => void }) {
  const [tree, setTree] = useState<IPTVNode>();
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const [failed, setFailed] = useState("");

  const fail = useCallback(
    (e: Error) => (e instanceof SignedOut ? onSignedOut(e) : notifications.error(e.message)),
    [onSignedOut],
  );

  useEffect(() => {
    api
      .iptvCategories()
      .then(setTree)
      .catch((e: Error) => (e instanceof SignedOut ? onSignedOut(e) : setFailed(e.message)));
  }, [onSignedOut]);

  const flip = (n: IPTVNode) => {
    api.flipIPTV(n.path, n.state !== "on").then(setTree).catch(fail);
  };

  if (failed) {
    return (
      <Paper withBorder p="md">
        <Text c="dimmed">{failed}</Text>
      </Paper>
    );
  }
  if (!tree) return <Loader size="sm" />;

  const want = query.trim().toLowerCase();
  const shown = matching(tree, want);

  const node = (n: IPTVNode, depth: number): React.ReactNode => {
    const pad = depth * 24;
    if (!n.children) {
      return (
        <div key={n.path}>
          <Divider />
          <Group justify="space-between" p="xs" pl={12 + pad} wrap="nowrap">
            <Text size="sm">{n.label}</Text>
            <Switch size="sm" checked={n.state === "on"} onChange={() => flip(n)} />
          </Group>
        </div>
      );
    }
    const expanded = !!open[n.path] || want !== "";
    return (
      <div key={n.path}>
        <Divider />
        <Group justify="space-between" p="sm" pl={12 + pad} wrap="nowrap">
          <Group
            gap="xs"
            wrap="nowrap"
            style={{ cursor: "pointer", flex: 1, minWidth: 0 }}
            onClick={() => setOpen({ ...open, [n.path]: !open[n.path] })}
          >
            {expanded ? <IconChevronDown size={16} /> : <IconChevronRight size={16} />}
            <Text truncate>{n.label}</Text>
            <Badge variant="light" color={n.state === "off" ? "gray" : "blue"} size="sm">
              {n.on} of {n.of}
            </Badge>
          </Group>
          <Switch checked={n.state === "on"} onChange={() => flip(n)} />
        </Group>
        <Collapse expanded={expanded}>{n.children.map((c) => node(c, depth + 1))}</Collapse>
      </div>
    );
  };

  return (
    <Stack gap="lg">
      <Stack gap={6} id="b-iptv-categories">
        <Text size="xs" fw={700} c="dimmed" tt="uppercase" lts={0.6} px={4}>
          Live TV categories
        </Text>
        <TextInput
          placeholder="Search categories"
          leftSection={<IconSearch size={16} />}
          value={query}
          onChange={(e) => setQuery(e.currentTarget.value)}
        />
        <Paper withBorder>
          <Group justify="space-between" p="sm">
            <Group gap="xs">
              <Text fw={600}>All categories</Text>
              <Badge variant="light" color={tree.state === "off" ? "gray" : "blue"} size="sm">
                {tree.on} of {tree.of}
              </Badge>
            </Group>
            <Switch checked={tree.state === "on"} onChange={() => flip(tree)} />
          </Group>
          {shown ? (shown.children ?? []).map((c) => node(c, 0)) : (
            <>
              <Divider />
              <Text c="dimmed" size="sm" p="sm">
                No categories found
              </Text>
            </>
          )}
        </Paper>
      </Stack>
      <Favorites pick={tree} fail={fail} />
    </Stack>
  );
}

function Favorites({ pick, fail }: { pick: IPTVNode; fail: (e: Error) => void }) {
  const [query, setQuery] = useState("");
  const [channels, setChannels] = useState<IPTVChannel[]>();
  const [more, setMore] = useState(0);

  useEffect(() => {
    const stop = new AbortController();
    const at = window.setTimeout(() => {
      api
        .iptvChannels(query, stop.signal)
        .then((r) => {
          setChannels(r.channels);
          setMore(r.more);
        })
        .catch((e: Error) => e.name !== "AbortError" && fail(e));
    }, typing);
    return () => {
      window.clearTimeout(at);
      stop.abort();
    };
  }, [query, pick, fail]);

  const star = (c: IPTVChannel) => {
    setChannels((list) => list?.map((x) => (x.id === c.id ? { ...x, favorite: !c.favorite } : x)));
    api.setIPTVFavorite(c.id, !c.favorite).catch(fail);
  };

  const favorites = (channels ?? []).filter((c) => c.favorite);
  const arranging = query.trim() === "" && favorites.length > 1;
  const move = (c: IPTVChannel, by: number) => {
    const at = favorites.findIndex((f) => f.id === c.id);
    if (!channels || at < 0 || at + by < 0 || at + by >= favorites.length) return;
    const next = moved(favorites, at, by);
    setChannels([...next, ...channels.filter((x) => !x.favorite)]);
    api.arrangeIPTVFavorites(next.map((x) => x.id)).catch(fail);
  };

  return (
    <Stack gap={6} id="b-iptv-favorites">
      <Text size="xs" fw={700} c="dimmed" tt="uppercase" lts={0.6} px={4}>
        Favorites
      </Text>
      <TextInput
        placeholder="Search channels"
        leftSection={<IconSearch size={16} />}
        value={query}
        onChange={(e) => setQuery(e.currentTarget.value)}
      />
      <Paper withBorder>
        {!channels ? (
          <Group p="sm">
            <Loader size="sm" />
          </Group>
        ) : channels.length === 0 ? (
          <Text c="dimmed" p="sm">
            No channels found
          </Text>
        ) : (
          channels.map((c, i) => (
            <div key={c.id}>
              {i > 0 && <Divider />}
              <Group justify="space-between" p="xs" px="sm" wrap="nowrap">
                <Text size="sm" truncate>
                  {c.name}
                </Text>
                <Group gap={2} wrap="nowrap">
                  {arranging && c.favorite && (
                    <>
                      <ActionIcon
                        variant="subtle"
                        onClick={() => move(c, -1)}
                        disabled={favorites[0]?.id === c.id}
                        aria-label="Move up"
                      >
                        <IconArrowUp size={16} />
                      </ActionIcon>
                      <ActionIcon
                        variant="subtle"
                        onClick={() => move(c, 1)}
                        disabled={favorites[favorites.length - 1]?.id === c.id}
                        aria-label="Move down"
                      >
                        <IconArrowDown size={16} />
                      </ActionIcon>
                    </>
                  )}
                  <ActionIcon variant="subtle" color={c.favorite ? "yellow" : "gray"} onClick={() => star(c)}>
                    {c.favorite ? <IconStarFilled size={18} /> : <IconStar size={18} />}
                  </ActionIcon>
                </Group>
              </Group>
            </div>
          ))
        )}
        {more > 0 && (
          <>
            <Divider />
            <Text c="dimmed" size="sm" p="sm">
              {more} more
            </Text>
          </>
        )}
      </Paper>
    </Stack>
  );
}
