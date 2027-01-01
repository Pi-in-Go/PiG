// pig:cell-mux-v1
// pig additive (D20): a physical reader survives an empty (parked) cell. Logical EOF retires just one admission, never its siblings or a later generation.

use crate::extension::segment::Runtime;
use crate::protocol::{Envelope, MAX_FRAME_SIZE, PongMsg, decode_frame, from_json_str};
use crate::transport::UnixStream;
use serde::Deserialize;
use serde_json::{Map, Value, value::RawValue};
use std::collections::{HashMap, HashSet, VecDeque};
use std::io::{self, BufReader, Read, Write};
use std::sync::{Arc, Condvar, LazyLock, Mutex, Weak};

#[cfg(all(test, unix))]
#[path = "packed_cell_tests.rs"]
mod tests;

const BROADCAST: u32 = 1 << 30;
const EOF: u32 = 3 << 30;
const ID_MASK: u32 = BROADCAST - 1;
const MAX_MEMBER_BACKLOG_FRAMES: usize = 4096;
const MAX_MEMBER_BACKLOG_BYTES: usize = 16 << 20;
static CELLS: LazyLock<Mutex<HashMap<String, Arc<Cell>>>> = LazyLock::new(Default::default);

type Frame = Envelope<Box<RawValue>>;

// Keep the generation after release: a member can still be handling a
// cancelled request when its physical slot is reused by another admission.
#[derive(Default)]
struct EventSlot {
    group: u32,
    generation: u64,
    args: Option<Value>,
}

struct Cell {
    writer: Mutex<UnixStream>,
    routes: Mutex<Routes>,
}

#[derive(Default)]
struct Routes {
    members: HashMap<u32, Arc<Member>>,
    slots: [EventSlot; 8],
    through: u32,
    ahead: HashSet<u32>,
}

impl Routes {
    fn remove(&mut self, id: u32) -> Option<Arc<Member>> {
        let member = self.members.remove(&id)?;
        if !self.members.values().any(|m| m.group == member.group) {
            for slot in &mut self.slots {
                if slot.group == member.group {
                    slot.args = None;
                }
            }
        }
        Some(member)
    }

    // Factories may connect out of order. An EOF before the factory dials also claims the route. Only gaps need storage across admissions.
    fn claim(&mut self, id: u32) -> bool {
        if id <= self.through {
            return false;
        }
        if id != self.through + 1 {
            return self.ahead.insert(id);
        }
        self.through = id;
        while self.ahead.remove(&(self.through + 1)) {
            self.through += 1;
        }
        true
    }
}

pub(crate) struct Member {
    pub(crate) id: u32,
    group: u32,
    cell: Weak<Cell>,
    inbox: Mutex<Inbox>,
    changed: Condvar,
}

#[derive(Default)]
struct Inbox {
    frames: VecDeque<(Box<Frame>, usize)>,
    bytes: usize,
    reading: bool,
    ready: bool,
    received: u64,
    applied: u64,
    revision: u64,
    closed: bool,
    stopping: bool,
    runtime: Weak<Runtime>,
}

#[derive(Debug)]
pub(crate) struct State {
    pub(crate) shared: Option<Arc<Map<String, Value>>>,
    pub(crate) page: Option<Arc<Value>>,
}

fn invalid() -> io::Error {
    io::Error::new(io::ErrorKind::InvalidData, "invalid packed cell frame")
}

fn closed() -> io::Error {
    io::Error::new(io::ErrorKind::BrokenPipe, "packed cell route closed")
}

impl Member {
    fn slot(&self, id: u64) -> usize {
        (self.group as usize ^ id as usize) % 8
    }

    pub(crate) fn store_event_args(&self, id: u64, value: Value) {
        if let Some(cell) = self.cell.upgrade() {
            let mut routes = cell.routes.lock().unwrap();
            if !routes.members.contains_key(&self.id) {
                return;
            }
            let slot = &mut routes.slots[self.slot(id)];
            if id > slot.generation {
                *slot = EventSlot {
                    group: self.group,
                    generation: id,
                    args: Some(value),
                };
            }
        }
    }

    pub(crate) fn load_event_args(&self, id: u64, drop: bool) -> Option<Value> {
        let cell = self.cell.upgrade()?;
        let mut routes = cell.routes.lock().unwrap();
        let slot = &mut routes.slots[self.slot(id)];
        if slot.group != self.group || slot.generation != id {
            return None;
        }
        if drop {
            slot.args.take()
        } else {
            slot.args.clone()
        }
    }

    pub(crate) fn release_event_args(&self, id: u64) {
        if let Some(cell) = self.cell.upgrade() {
            let mut routes = cell.routes.lock().unwrap();
            let slot = &mut routes.slots[self.slot(id)];
            if id > slot.generation || (id == slot.generation && self.group == slot.group) {
                *slot = EventSlot {
                    group: self.group,
                    generation: id,
                    args: None,
                };
            }
        }
    }

    pub(crate) fn connect(route: &str) -> io::Result<Arc<Self>> {
        let mut parts = route.splitn(3, ':');
        let mut number = || {
            parts
                .next()
                .and_then(|s| s.parse::<u32>().ok())
                .filter(|n| (1..=ID_MASK).contains(n))
                .ok_or_else(invalid)
        };
        let id = number()?;
        let group = number()?;
        let address = parts.next().filter(|s| !s.is_empty()).ok_or_else(invalid)?;
        let mut cells = CELLS.lock().unwrap();
        let cell = match cells.get(address) {
            Some(cell) => cell.clone(),
            None => {
                let wire = UnixStream::connect(address)?;
                wire.set_write_timeout(Some(std::time::Duration::from_secs(5)))?;
                let cell = Arc::new(Cell {
                    writer: Mutex::new(wire.try_clone()?),
                    routes: Mutex::new(Routes::default()),
                });
                let reader = cell.clone();
                let name = address.to_owned();
                std::thread::Builder::new()
                    .name("pig-cell-reader".into())
                    .stack_size(8 * 1024 * 1024)
                    .spawn(move || reader.serve(name, wire))?;
                cells.insert(address.to_owned(), cell.clone());
                cell
            }
        };
        let mut routes = cell.routes.lock().unwrap();
        if !routes.claim(id) {
            return Err(closed());
        }
        let member = Arc::new(Self {
            id,
            group,
            cell: Arc::downgrade(&cell),
            inbox: Mutex::new(Inbox::default()),
            changed: Condvar::new(),
        });
        routes.members.insert(id, member.clone());
        Ok(member)
    }

    pub(crate) fn bind(&self, runtime: &Arc<Runtime>) {
        self.inbox.lock().unwrap().runtime = Arc::downgrade(runtime);
    }

    pub(crate) fn unbind(&self) {
        let mut inbox = self.inbox.lock().unwrap();
        inbox.stopping = true;
        self.changed.notify_all();
    }

    pub(crate) fn peer(&self, id: u32) -> Option<Arc<Runtime>> {
        let cell = self.cell.upgrade()?;
        let peer = {
            let routes = cell.routes.lock().unwrap();
            routes.members.get(&self.id)?;
            routes.members.get(&id)?.clone()
        };
        if peer.group != self.group {
            return None;
        }
        // A state publication, request start reservation or run signal can precede the lead on another stream. Wait for its consumer, not for any handler to return.
        let mut inbox = peer.inbox.lock().unwrap();
        if !inbox.ready {
            return None;
        }
        let through = inbox.received;
        while !inbox.closed && !inbox.stopping && inbox.applied < through {
            inbox = peer.changed.wait(inbox).unwrap();
        }
        if inbox.closed || inbox.stopping {
            None
        } else {
            inbox.runtime.upgrade()
        }
    }

    fn deliver(&self, frame: Frame, size: usize, revision: Option<u64>) -> bool {
        let mut inbox = self.inbox.lock().unwrap();
        if inbox.closed || revision.is_some_and(|r| r <= inbox.revision) {
            return true;
        }
        if inbox.frames.len() >= MAX_MEMBER_BACKLOG_FRAMES
            || inbox.bytes.saturating_add(size) > MAX_MEMBER_BACKLOG_BYTES
        {
            return false;
        }
        if let Some(revision) = revision {
            inbox.revision = revision;
        }
        inbox.ready |= frame.msg_type == "ready";
        inbox.received += 1;
        inbox.bytes += size;
        inbox.frames.push_back((Box::new(frame), size));
        self.changed.notify_all();
        true
    }

    pub(crate) fn receive(&self) -> io::Result<Frame> {
        let mut inbox = self.inbox.lock().unwrap();
        if inbox.reading {
            inbox.applied += 1;
            self.changed.notify_all();
        }
        while inbox.frames.is_empty() && !inbox.closed {
            inbox = self.changed.wait(inbox).unwrap();
        }
        let (frame, size) = inbox.frames.pop_front().ok_or_else(closed)?;
        inbox.bytes = inbox.bytes.saturating_sub(size);
        inbox.reading = true;
        self.changed.notify_all();
        Ok(*frame)
    }

    fn end(&self, discard: bool) {
        let mut inbox = self.inbox.lock().unwrap();
        inbox.closed = true;
        if discard {
            inbox.frames.clear();
            inbox.bytes = 0;
        }
        self.changed.notify_all();
    }

    pub(crate) fn close(&self) {
        // A retained Context must not pin undelivered frames after the main loop stops.
        // Discard buffered frames before sending EOF so neither the consumer nor a
        // host observing EOF can read undelivered frames through receive().
        self.end(true);
        self.detach_route();
    }

    fn detach(&self) {
        self.end(false);
        self.detach_route();
    }

    fn detach_route(&self) {
        if let Some(cell) = self.cell.upgrade()
            && cell.routes.lock().unwrap().remove(self.id).is_some()
        {
            let mut eof = [0; 8];
            eof[..4].copy_from_slice(&4u32.to_be_bytes());
            eof[4..].copy_from_slice(&(EOF | self.id).to_be_bytes());
            let _ = cell.write(&eof, None);
        }
    }

    pub(crate) fn send(&self, frame: &[u8]) -> io::Result<()> {
        self.cell
            .upgrade()
            .ok_or_else(closed)?
            .write(frame, Some(self))
    }
}

impl Cell {
    fn write(&self, frame: &[u8], owner: Option<&Member>) -> io::Result<()> {
        let mut wire = self.writer.lock().unwrap();
        if owner.is_some_and(|s| s.inbox.lock().unwrap().closed) {
            return Err(closed());
        }
        // A partial frame leaves no safe boundary from which the next writer can continue.
        wire.write_all(frame).inspect_err(|_| {
            let _ = wire.shutdown(std::net::Shutdown::Both);
        })
    }

    fn serve(&self, address: String, wire: UnixStream) {
        let mut reader = BufReader::with_capacity(64 * 1024, wire);
        let _ = self.read(&mut reader);
        let _ = reader.get_ref().shutdown(std::net::Shutdown::Both);
        CELLS.lock().unwrap().remove(&address);
        for (_, member) in self.routes.lock().unwrap().members.drain() {
            member.end(false);
        }
    }

    fn read(&self, reader: &mut impl Read) -> io::Result<()> {
        let mut header = [0; 8];
        let mut bytes = Vec::new();
        loop {
            reader.read_exact(&mut header)?;
            let size = u32::from_be_bytes(header[..4].try_into().unwrap());
            let route = u32::from_be_bytes(header[4..].try_into().unwrap());
            let (kind, id) = (route & EOF, route & ID_MASK);
            if id == 0 || !(4..=MAX_FRAME_SIZE + 4).contains(&size) || (size == 4) != (kind == EOF)
            {
                return Err(invalid());
            }
            if kind == EOF {
                let mut routes = self.routes.lock().unwrap();
                if let Some(member) = routes.remove(id) {
                    member.end(false);
                } else {
                    routes.claim(id);
                }
                continue;
            }
            let member = if kind == BROADCAST {
                None
            } else {
                let member = self.routes.lock().unwrap().members.get(&id).cloned();
                if member.is_none() {
                    let n = u64::from(size - 4);
                    if io::copy(&mut reader.take(n), &mut io::sink())? != n {
                        return Err(closed());
                    }
                    continue;
                }
                member
            };
            bytes.resize((size - 4) as usize, 0);
            reader.read_exact(&mut bytes)?;
            if let Some(member) = member {
                match decode_frame(&bytes) {
                    Ok(frame) if frame.msg_type == "ping" => {
                        if let Some(ping) = frame.ping {
                            let pong = Envelope::<Value> {
                                msg_type: "pong".into(),
                                pong: Some(PongMsg { nonce: ping.nonce }),
                                ..Default::default()
                            };
                            let _ =
                                member.send(&crate::protocol::Connection::encode_frame(&pong, id)?);
                        }
                    }
                    Ok(frame) => {
                        if !member.deliver(frame, bytes.len(), None) {
                            member.close();
                        }
                    }
                    Err(_) => member.detach(),
                }
            } else if self.publish(id, &bytes).is_err() {
                let rejected: Vec<_> = self
                    .routes
                    .lock()
                    .unwrap()
                    .members
                    .values()
                    .filter(|s| s.group == id)
                    .cloned()
                    .collect();
                for member in rejected {
                    member.detach();
                }
            }
            if bytes.capacity() > 256 * 1024 {
                bytes = Vec::new();
            }
        }
    }

    fn publish(&self, group: u32, data: &[u8]) -> io::Result<()> {
        #[derive(Deserialize)]
        struct Publication {
            #[serde(rename = "type")]
            kind: String,
            notify: Notify,
        }
        #[derive(Deserialize)]
        struct Notify {
            method: String,
            args: Update,
        }
        #[derive(Deserialize)]
        struct Update {
            state_revision: u64,
            state: Option<Map<String, Value>>,
            pages: Option<Vec<Value>>,
            members: Vec<Recipient>,
        }
        #[derive(Deserialize)]
        struct Recipient {
            stream: u32,
            #[serde(default)]
            page: usize,
        }
        let frame: Publication = from_json_str(std::str::from_utf8(data).map_err(|_| invalid())?)?;
        let update = frame.notify.args;
        let pages = update.pages.unwrap_or_default();
        if frame.kind != "notify"
            || frame.notify.method != "state_update"
            || update.state_revision == 0
            || update.members.iter().any(|r| r.page > pages.len())
        {
            return Err(invalid());
        }
        // The log page belongs only to its named recipients. get_flag reads the host on the member's own route.
        let shared = update.state.map(Arc::new);
        let pages: Vec<_> = pages.into_iter().map(Arc::new).collect();
        let per_member = data.len() / update.members.len().max(1);
        for recipient in update.members {
            let member = self
                .routes
                .lock()
                .unwrap()
                .members
                .get(&recipient.stream)
                .cloned();
            if let Some(member) = member.filter(|m| m.group == group) {
                let page = recipient.page.checked_sub(1).map(|i| pages[i].clone());
                if !member.deliver(
                    Frame {
                        msg_type: "notify".into(),
                        cell_state: Some(State {
                            shared: shared.clone(),
                            page,
                        }),
                        ..Default::default()
                    },
                    per_member,
                    Some(update.state_revision),
                ) {
                    member.close();
                }
            }
        }
        Ok(())
    }
}
