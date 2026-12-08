import { useEffect, useState } from "react";
import { Alert, Button, Group, NumberInput, Paper, Stack, Text, Textarea, Title } from "@mantine/core";
import { api, type VideoState } from "./api";

export function Video() {
 const [url, setURL] = useState("");
 const [state,setState]=useState<VideoState>({state:"idle",position:0,duration:0,width:0,height:0,frames:0,seekable:false});
 const [position,setPosition]=useState<number|string>(0);
 const [busy,setBusy]=useState(false);
 const [error,setError]=useState("");
 useEffect(()=>{
  let stopped=false;
  const refresh=()=>api.video().then(s=>{if(!stopped)setState(s)},()=>{if(!stopped)setError("Could not read playback status")});
  refresh(); const timer=window.setInterval(refresh,1000);
  return ()=>{stopped=true;window.clearInterval(timer)};
 },[]);
 const command=async(action:"load"|"play"|"pause"|"stop"|"seek"|"next"|"previous")=>{
  setBusy(true);setError("");
  try {await api.videoCommand({action,...(action==="load"?{...(url.includes("\n")?{urls:url.split(/\r?\n/).map(x=>x.trim()).filter(Boolean)}:{url:url.trim()})}:{}),...(action==="seek"?{position:Number(position)}:{})});setState(await api.video())}
  catch(e){setError(e instanceof Error?e.message:"Playback failed")}
  finally{setBusy(false)}
 };
 const active=state.state!=="idle"&&state.state!=="error";
 return <Stack maw={760}>
  <Title order={2}>Video</Title>
  <Text c="dimmed">Play a direct video, stream, or public YouTube / YouTube Music video on this device. No Chromecast connection is needed.</Text>
  <Paper withBorder p="md"><Stack>
   <form onSubmit={e=>{e.preventDefault();void command("load")}}>
    <Stack>
     <Textarea autosize minRows={2} maxRows={8} label="Video or stream URL" description="One URL for a video, or one URL per line for an ordered playlist (up to 100)." placeholder="https://example.com/video.mp4" value={url} onChange={e=>setURL(e.currentTarget.value)} required autoComplete="off" />
     <Button type="submit" loading={busy} disabled={!url.trim()}>Play on device</Button>
    </Stack>
   </form>
   <Text size="sm" c="dimmed">Paste a YouTube or YouTube Music link to a video, song, podcast episode, Short or live stream, or a direct MP4 (H.264/AAC). Configure SMB under Connected services → SMB, then use smb://media/folder/video.mp4. YouTube uses the native YouTube app player. Manage accounts in the YouTube app on the device; there is no separate browser sign-in. Premium or restricted-content support is not guaranteed. YouTube playlist-only links and restricted content are not supported. Multiple individual links play in the supplied order. Previous/Next video moves inside that list without wrapping, starting the adjacent video from the beginning. Stop clears the queue; a new request replaces it. An unplayable item stops the queue with an error. The device must be able to reach the URL.</Text>
  </Stack></Paper>
  {(error||state.error)&&<Alert color="red" title="Playback error">{error||state.error}</Alert>}
  <Paper withBorder p="md"><Stack>
   <Text role="status">Status: {state.state} · {state.position.toFixed(1)} / {state.duration.toFixed(1)} s</Text>
   {state.width>0&&<Text size="sm">{state.width} × {state.height} · {state.frames} video frames</Text>}
   {(state.playlist_length??0)>1&&<Text size="sm">Playlist: {state.playlist_index} / {state.playlist_length}</Text>}
   <Group>
    <Button variant="default" disabled={busy||!state.has_previous} onClick={()=>void command("previous")}>Previous video</Button>
    <Button variant="default" disabled={busy||!state.has_next} onClick={()=>void command("next")}>Next video</Button>
    <Button disabled={busy||!active||state.state==="loading"} onClick={()=>void command(state.state==="paused"?"play":"pause")}>{state.state==="paused"?"Resume":"Pause"}</Button>
    <Button variant="default" disabled={busy||state.state==="idle"} onClick={()=>void command("stop")}>Stop</Button>
   </Group>
   <Group align="end">
    <NumberInput label="Jump to (seconds)" min={0} max={state.duration||undefined} value={position} onChange={setPosition} disabled={!state.seekable} />
    <Button variant="default" disabled={busy||!active||!state.seekable||position===""} onClick={()=>void command("seek")}>Seek</Button>
   </Group>
  </Stack></Paper>
 </Stack>;
}
