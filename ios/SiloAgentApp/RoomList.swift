import Observation
import SiloClient
import SwiftUI

/// The sidebar's Rooms, under the Bots: the current Workspace's rooms, the newest first, each with
/// its Bots' crests, its last line and what is unread. The plus makes a new one. Web: `room/RoomList.tsx`.
struct RoomList: View {
    @Environment(AppModel.self) private var model
    @Environment(SpaceModel.self) private var spaces
    let newRoom: () -> Void

    var body: some View {
        let directory = RoomDirectory.shared
        let mine = directory.spaceID == spaces.currentID ? directory.rooms : []
        VStack(spacing: 2) {
            HStack(spacing: 8) {
                SectionLabel(text: "Rooms")
                Button(action: newRoom) {
                    Image(systemName: "plus").font(.system(size: 15, weight: .medium))
                }
                .buttonStyle(.glyph(tint: Theme.ink2, side: 36))
                .accessibilityLabel("New room")
            }
            .padding(.leading, 8)
            .frame(minHeight: 36)
            ForEach(mine, id: \.id) { RoomRow(room: $0) }
            if directory.loaded && directory.spaceID == spaces.currentID && mine.isEmpty {
                Text("Bring several Bots and people into one conversation.")
                    .font(.silo(12.5))
                    .foregroundStyle(Theme.ink3)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 6)
            }
        }
        .padding(.top, 14)
        // Asked every five seconds while the sidebar is drawn, as the web polls it.
        .task(id: spaces.currentID) {
            while !Task.isCancelled {
                await directory.load(spaceID: spaces.currentID ?? "")
                try? await Task.sleep(for: .seconds(5))
            }
        }
    }
}

/// One room: its first two Bots' crests (lit while one works or needs you), its name with when it
/// last said something, and under it the last line with its writer, else that there is none.
private struct RoomRow: View {
    @Environment(AppModel.self) private var model
    let room: Silo_V1_Room

    private var on: Bool { model.roomID == room.id }

    var body: some View {
        let working = anyWorking(room.bots)
        let needs = room.bots.contains(where: \.needsYou)
        let when = shortWhen(room.lastAt)
        let unread = Int(room.unread)
        let shape = RoundedRectangle(cornerRadius: Theme.Radius.control, style: .continuous)
        Button { model.openRoom(room.id) } label: {
            HStack(spacing: 12) {
                crests
                    .overlay(alignment: .topTrailing) {
                        if working || needs {
                            Lamp(status: needs ? .needsYou : .working, ground: on ? Theme.surface : Theme.well).offset(x: 2, y: -2)
                        }
                    }
                VStack(alignment: .leading, spacing: 2) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(room.title).font(.silo(14.5, .medium)).foregroundStyle(Theme.ink).lineLimit(1)
                        Spacer(minLength: 0)
                        if !when.isEmpty {
                            Text(when).font(.silo(11.5)).monospacedDigit().foregroundStyle(Theme.ink3)
                        }
                    }
                    HStack(spacing: 8) {
                        Text(room.lastMessage.isEmpty ? "No messages yet" : "\(room.lastAuthor): \(room.lastMessage)")
                            .font(.silo(12.5))
                            .foregroundStyle(Theme.ink3)
                            .lineLimit(1)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        if unread > 0 && !on { UnreadBadge(count: unread) }
                    }
                }
            }
            .padding(.leading, 12)
            .padding(.trailing, 12)
            .padding(.vertical, 10)
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .background(on ? Theme.surface : .clear, in: shape)
        .shadow(color: Theme.shade.opacity(on ? 0.06 : 0), radius: 1, y: 1)
        .overlay(alignment: .leading) { ActiveBar(on: on).padding(.vertical, 10) }
        .animation(Motion.state, value: on)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(room.title), room\(needs ? ", needs you" : working ? ", at work" : "")\(unread > 0 ? ", \(unread) unread" : "")")
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    /// One Bot fills the square; two share it, the second over the first's corner.
    private var crests: some View {
        ZStack {
            if room.bots.count > 1 {
                CrestView(index: room.bots[0].crest, size: 24).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                CrestView(index: room.bots[1].crest, size: 24)
                    .padding(2)
                    .background(on ? Theme.surface : Theme.well, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing)
                    .offset(x: 2, y: 2)
            } else if let bot = room.bots.first {
                CrestView(index: bot.crest, size: 36)
            }
        }
        .frame(width: 36, height: 36)
    }
}

/// A new room in the current Workspace: a name, the Bots in it (ones the caller manages) and who else
/// talks there (people who are on every one of those Bots). Web: `room/NewRoomPage.tsx`.
struct NewRoomView: View {
    @Environment(AppModel.self) private var model
    @Environment(SpaceModel.self) private var spaces
    @Environment(\.dismiss) private var dismiss

    @State private var title = ""
    @State private var picked: [String] = []
    @State private var users: Set<String> = []
    @State private var people: [Silo_V1_SpacePerson] = []
    @State private var busy = false
    @State private var error: String?

    private var spaceID: String { spaces.currentID ?? "" }
    private var mine: [Silo_V1_Bot] { model.bots.filter { $0.spaceID == spaceID && $0.role == "manage" } }
    private var me: String { people.first(where: \.you)?.userID ?? "" }

    /// The people who are not the caller, each with the first picked Bot they are not on.
    private var others: [RoomCandidate] {
        let chosen = mine.filter { picked.contains($0.id) }.map { BotPeople(id: $0.id, people: $0.people.map(\.userID)) }
        let names = Dictionary(mine.map { ($0.id, $0.name) }, uniquingKeysWith: { a, _ in a })
        return eligible(people.filter { !$0.you }.map(\.userID), bots: chosen, me: me, names: names)
    }

    var body: some View {
        // Someone picked who is not on a Bot picked after them is left out.
        let going = others.filter { $0.why.isEmpty && users.contains($0.userID) }.map(\.userID)
        VStack(spacing: 0) {
            SheetHead(title: spaces.current.map { "New room in \($0.name)" } ?? "New room", onCancel: { dismiss() }, confirm: {
                if busy {
                    Spinner().frame(width: 40, height: 32)
                } else {
                    Button("Create") { create(going) }
                        .buttonStyle(.ink)
                        .disabled(picked.isEmpty)
                }
            })
            PageScroll(spacing: 18) {
                Text("A conversation you share with several Bots and people. Every Bot hears what is said there; each keeps its own work, tools and rules.")
                    .font(.silo(14))
                    .foregroundStyle(Theme.ink2)
                    .fixedSize(horizontal: false, vertical: true)
                SiloField(label: "Name", prompt: "Launch plan", text: $title)
                if mine.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        SectionLabel(text: "Bots")
                        Text("You manage no Bot here yet.").font(.silo(13)).foregroundStyle(Theme.ink3)
                    }
                    .padding(.horizontal, 4)
                } else {
                    PanelSection(title: "Bots", footer: "The Bots you manage in this workspace.") {
                        ForEach(mine, id: \.id) { bot in
                            Toggle(isOn: Binding(get: { picked.contains(bot.id) }, set: { on in
                                if on { picked.append(bot.id) } else { picked.removeAll { $0 == bot.id } }
                            })) {
                                HStack(spacing: 10) {
                                    CrestView(index: bot.crest, size: 24)
                                    Text(bot.name).font(.silo(15)).foregroundStyle(Theme.ink).lineLimit(1)
                                }
                            }
                            .padding(.horizontal, 14)
                            .frame(minHeight: 48)
                        }
                    }
                }
                if !others.isEmpty {
                    PanelSection(title: "People", footer: "Everyone in a room is on every Bot in it: someone who is not on one of yours cannot join.") {
                        ForEach(others, id: \.userID) { candidate in
                            let email = people.first { $0.userID == candidate.userID }?.email ?? ""
                            let why = candidate.why.isEmpty ? "" : "Not on \(candidate.why)"
                            Toggle(isOn: Binding(get: { why.isEmpty && users.contains(candidate.userID) }, set: { on in
                                if on { users.insert(candidate.userID) } else { users.remove(candidate.userID) }
                            })) {
                                HStack(spacing: 10) {
                                    Initials(email: email, size: 22)
                                    VStack(alignment: .leading, spacing: 1) {
                                        Text(email).font(.silo(15)).strikethrough(!why.isEmpty)
                                            .foregroundStyle(why.isEmpty ? Theme.ink : Theme.ink3)
                                            .lineLimit(1).truncationMode(.middle)
                                        if !why.isEmpty { Text(why).font(.silo(12)).foregroundStyle(Theme.ink3) }
                                    }
                                }
                            }
                            .disabled(!why.isEmpty)
                            .padding(.horizontal, 14)
                            .frame(minHeight: 48)
                        }
                    }
                }
                if let error { ErrorLine(text: error) }
            }
        }
        .task(id: spaceID) {
            guard !spaceID.isEmpty else { return }
            people = (try? await model.client.listSpacePeople(spaceID: spaceID).people) ?? []
        }
    }

    private func create(_ going: [String]) {
        guard !picked.isEmpty, !busy else { return }
        busy = true
        error = nil
        Task {
            do {
                let room = try await model.client.createRoom(spaceID: spaceID, title: title.trimmingCharacters(in: .whitespacesAndNewlines),
                                                             botIDs: picked, userIDs: going)
                await RoomDirectory.shared.reload()
                dismiss()
                model.openRoom(room.id)
            } catch {
                busy = false
                self.error = (error as? SiloError)?.errorDescription ?? error.localizedDescription
            }
        }
    }
}
