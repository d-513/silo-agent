import Observation
import SiloClient
import SwiftUI

/// A room: the conversation several Bots and people share, in the Bot's place. The thread is the
/// room's own transcript; each Bot's work stays in its seat, which only its managers open. Who is in
/// the room, who answers, and leaving or deleting it are a sheet from the head. Web: `room/RoomPage.tsx`.
struct RoomPage: View {
    @Environment(AppModel.self) private var model
    @State private var stream: RoomModel
    @State private var panel = false

    init(roomID: String) {
        _stream = State(initialValue: RoomModel(roomID: roomID))
    }

    private var refs: [RoomBotRef] { (stream.room?.bots ?? []).map { RoomBotRef(id: $0.botID, name: $0.name) } }

    var body: some View {
        VStack(spacing: 0) {
            head
            if let gone = stream.gone {
                goneView(gone)
            } else {
                RoomThread(messages: stream.messages, earlier: stream.earlier, bots: stream.room?.bots ?? [], refs: refs)
                    .frame(maxHeight: .infinity)
                if let room = stream.room {
                    RoomWorking(bots: room.bots)
                    RoomComposer(room: room, refs: refs)
                }
            }
        }
        .background(Theme.canvas.ignoresSafeArea())
        .task { stream.start() }
        .onDisappear { stream.stop() }
        .sheet(isPresented: $panel) {
            RoomPanel(stream: stream).siloSheet()
        }
    }

    private var head: some View {
        HStack(spacing: 2) {
            MenuGlyph()
            Button { if stream.room != nil { panel = true } } label: {
                HStack(spacing: 10) {
                    RoomFaces(bots: stream.room?.bots ?? [], size: 28)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(stream.room?.title ?? "").font(.silo(15, .semibold)).foregroundStyle(Theme.ink).lineLimit(1)
                        Text(who).font(.silo(12, .medium)).foregroundStyle(Theme.ink3).lineLimit(1)
                    }
                    Spacer(minLength: 0)
                }
                .padding(.leading, 6)
                .padding(.trailing, 8)
                .frame(height: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.press)
            .accessibilityLabel("\(stream.room?.title ?? "Room"), \(who). Who is in this room")
            if let room = stream.room, anyWorking(room.bots) {
                Button {
                    Task {
                        do { try await model.client.stopRoom(roomID: room.id) } catch { await model.report(error) }
                    }
                } label: {
                    HStack(spacing: 6) {
                        RoundedRectangle(cornerRadius: 2, style: .continuous).frame(width: 9, height: 9)
                        Text("Stop all")
                    }
                }
                .buttonStyle(.quiet)
                .controlSize(.small)
                .transition(.opacity)
            }
            Button { panel = true } label: {
                Image(systemName: "person.2").font(.system(size: 16))
            }
            .buttonStyle(.glyph(tint: Theme.ink2))
            .disabled(stream.room == nil)
            .accessibilityLabel("Who is in this room")
        }
        .padding(.horizontal, 4)
        .frame(height: 48)
        .background(Theme.well.ignoresSafeArea(edges: .top))
        .animation(Motion.state, value: stream.room.map { anyWorking($0.bots) } ?? false)
    }

    /// Who is here, as the head's second line.
    private var who: String {
        guard let room = stream.room else { return "" }
        let bots = room.bots.count == 1 ? "1 Bot" : "\(room.bots.count) Bots"
        let people = room.people.count == 1 ? "1 person" : "\(room.people.count) people"
        return "\(bots) · \(people)"
    }

    private func goneView(_ reason: String) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("This room is not open to you").font(.silo(22, .medium)).foregroundStyle(Theme.ink)
            Text(reason).font(.silo(15)).foregroundStyle(Theme.ink2)
            Button("Back to Bots") {
                model.openRoom(nil)
                Task { await RoomDirectory.shared.reload() }
            }
            .buttonStyle(.quiet)
            .padding(.top, 6)
            Spacer()
        }
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .rise()
    }
}

/// A room's Bots as small overlapping crests, each lit while it works.
struct RoomFaces: View {
    let bots: [Silo_V1_RoomBot]
    var size: CGFloat = 24

    var body: some View {
        HStack(spacing: -size * 0.3) {
            ForEach(bots.prefix(3), id: \.botID) { bot in
                CrestView(index: bot.crest, size: size, state: bot.working ? .working : .idle)
                    .padding(2)
                    .background(Theme.well, in: RoundedRectangle(cornerRadius: size * 0.3, style: .continuous))
            }
        }
        .accessibilityHidden(true)
    }
}

/// The transcript: notices in the middle, a Bot's words under its crest and name, a person's in a
/// bubble (yours on the right) with the Bots it names in cobalt. A writer going on within five
/// minutes is not headed again.
private struct RoomThread: View {
    let messages: [Silo_V1_RoomMessage]
    let earlier: Bool
    let bots: [Silo_V1_RoomBot]
    let refs: [RoomBotRef]
    @State private var atBottom = true
    @State private var dragging = false
    private static let end = "room-end"

    var body: some View {
        let crests = Dictionary(bots.map { ($0.botID, $0) }, uniquingKeysWith: { a, _ in a })
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 16) {
                    if earlier {
                        Text("Older messages are not shown.")
                            .font(.silo(12.5))
                            .foregroundStyle(Theme.ink3)
                            .frame(maxWidth: .infinity)
                    }
                    if messages.isEmpty && !bots.isEmpty { empty }
                    ForEach(Array(messages.enumerated()), id: \.element.id) { index, m in
                        RoomMessageView(m: m, bot: crests[m.botID], refs: refs,
                                        same: sameWriter(index > 0 ? messages[index - 1] : nil, m))
                            .id(m.id)
                    }
                    Color.clear.frame(height: 1).id(Self.end)
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 14)
                .frame(maxWidth: 760, alignment: .leading)
                .frame(maxWidth: .infinity)
            }
            .scrollDismissesKeyboard(.interactively)
            .onScrollGeometryChange(for: Bool.self) { geometry in
                let seen = geometry.contentOffset.y + geometry.containerSize.height - geometry.contentInsets.bottom
                return seen >= geometry.contentSize.height - 80
            } action: { _, value in
                if value || dragging { atBottom = value }
            }
            .onScrollPhaseChange { _, phase in
                dragging = phase == .interacting || phase == .decelerating
            }
            .onChange(of: messages.count) { old, new in
                let last = messages.last
                // Your own message always brings you to the end; others only while you are there.
                guard atBottom || last?.mine == true else { return }
                atBottom = true
                if new - old > 3 || old == 0 {
                    proxy.scrollTo(Self.end, anchor: .bottom)
                } else {
                    withAnimation(Motion.quiet(0.2)) { proxy.scrollTo(Self.end, anchor: .bottom) }
                }
            }
            .onAppear { proxy.scrollTo(Self.end, anchor: .bottom) }
        }
    }

    private var empty: some View {
        VStack(spacing: 14) {
            HStack(spacing: -14) {
                ForEach(bots.prefix(4), id: \.botID) { bot in
                    CrestView(index: bot.crest, size: 56)
                        .padding(3)
                        .background(Theme.canvas, in: RoundedRectangle(cornerRadius: 17, style: .continuous))
                }
            }
            Text("Every Bot here hears what you write. Name one with @ to have it answer; the others speak up only when they have something to add.")
                .font(.silo(15))
                .foregroundStyle(Theme.ink2)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 420)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 56)
        .rise()
    }
}

private struct RoomMessageView: View {
    let m: Silo_V1_RoomMessage
    let bot: Silo_V1_RoomBot?
    let refs: [RoomBotRef]
    let same: Bool

    var body: some View {
        if m.kind == "notice" {
            Text(m.body)
                .font(.silo(12.5))
                .foregroundStyle(Theme.ink3)
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
                .rise()
        } else if !m.botID.isEmpty {
            botMessage
        } else {
            personMessage
        }
    }

    private var botMessage: some View {
        HStack(alignment: .top, spacing: 12) {
            Group {
                if same { Color.clear } else { CrestView(index: bot?.crest ?? 0, size: 28) }
            }
            .frame(width: 28, height: same ? 1 : 28)
            .padding(.top, 2)
            VStack(alignment: .leading, spacing: 4) {
                if !same {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(m.author).font(.silo(14.5, .medium)).foregroundStyle(Theme.ink)
                        Text(When.clock(m.createdAt)).font(.silo(11.5)).monospacedDigit().foregroundStyle(Theme.ink3)
                    }
                }
                ProseView(text: m.body)
                    .textSelection(.enabled)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .rise()
    }

    private var personMessage: some View {
        VStack(alignment: m.mine ? .trailing : .leading, spacing: 4) {
            if !same {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    if !m.mine { Text(m.author).font(.silo(12.5, .medium)).foregroundStyle(Theme.ink2) }
                    Text(When.clock(m.createdAt)).font(.silo(11.5)).monospacedDigit().foregroundStyle(Theme.ink3)
                }
                .padding(.horizontal, 4)
            }
            Text(marked)
                .font(.silo(16))
                .foregroundStyle(Theme.ink)
                .textSelection(.enabled)
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(Theme.well, in: UnevenRoundedRectangle(topLeadingRadius: Theme.Radius.bubble,
                                                                  bottomLeadingRadius: m.mine ? Theme.Radius.bubble : 6,
                                                                  bottomTrailingRadius: m.mine ? 6 : Theme.Radius.bubble,
                                                                  topTrailingRadius: Theme.Radius.bubble, style: .continuous))
                .frame(maxWidth: 560, alignment: m.mine ? .trailing : .leading)
        }
        .frame(maxWidth: .infinity, alignment: m.mine ? .trailing : .leading)
        .padding(m.mine ? .leading : .trailing, 40)
        .rise(from: m.mine ? 56 : 8)
    }

    /// The text with the Bots it names in cobalt.
    private var marked: AttributedString {
        var out = AttributedString()
        for part in roomParts(m.body, bots: refs) {
            var run = AttributedString(part.text)
            if part.mention != nil {
                run.foregroundColor = Theme.cobalt
                run.font = .silo(16, .medium)
            }
            out += run
        }
        return out
    }
}

/// Which Bots are at it now, and on what; one that waits on an approval this person may answer says
/// so. A manager may open its seat, the work behind its messages.
private struct RoomWorking: View {
    @Environment(AppModel.self) private var model
    let bots: [Silo_V1_RoomBot]

    var body: some View {
        let busy = bots.filter(\.working)
        VStack(alignment: .leading, spacing: 2) {
            ForEach(busy, id: \.botID) { bot in
                HStack(spacing: 8) {
                    Lamp(status: bot.needsYou ? .needsYou : .working)
                    Text(bot.name).font(.silo(13, .medium)).foregroundStyle(Theme.ink).lineLimit(1)
                    Text(bot.needsYou ? "waits for your approval" : bot.step.isEmpty ? "is thinking…" : "is using \(bot.step)")
                        .font(.silo(13))
                        .foregroundStyle(bot.needsYou ? Theme.vermilion : Theme.ink3)
                        .lineLimit(1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if !bot.chatID.isEmpty {
                        Button("See its work") { model.open(SiloLink.chat(bot: bot.botID, chat: bot.chatID)) }
                            .font(.silo(13, .medium))
                            .foregroundStyle(Theme.cobalt)
                            .buttonStyle(.press)
                    }
                }
                .frame(minHeight: 26)
                .transition(.rise)
            }
        }
        .padding(.horizontal, 18)
        .padding(.bottom, busy.isEmpty ? 0 : 6)
        .frame(maxWidth: 760, alignment: .leading)
        .frame(maxWidth: .infinity)
        .animation(Motion.state, value: busy.map(\.botID))
    }
}

/// The room's composer: the message, a chip per Bot that puts its @Name in, and send. In a room
/// where only the named answer, it says so under it.
private struct RoomComposer: View {
    @Environment(AppModel.self) private var model
    let room: Silo_V1_Room
    let refs: [RoomBotRef]
    @State private var draft = ""
    @State private var busy = false
    @State private var error: String?
    @FocusState private var focused: Bool

    private var canSend: Bool { !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !busy }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Theme.Radius.composer, style: .continuous)
        VStack(alignment: .leading, spacing: 6) {
            if let error { ErrorLine(text: error).padding(.horizontal, 4) }
            VStack(alignment: .leading, spacing: 4) {
                TextField("", text: $draft, prompt: Text("Message the room…").foregroundStyle(Theme.ink3), axis: .vertical)
                    .font(.silo(16))
                    .foregroundStyle(Theme.ink)
                    .tint(Theme.cobalt)
                    .lineLimit(1...7)
                    .focused($focused)
                    .padding(.horizontal, 10)
                    .padding(.top, 8)
                    .padding(.bottom, 4)
                    .accessibilityLabel("Message the room")
                HStack(spacing: 4) {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 2) {
                            ForEach(refs, id: \.id) { ref in
                                Button("@\(ref.name)") {
                                    draft = mention(draft, name: ref.name, bots: refs)
                                    focused = true
                                }
                                .buttonStyle(.ghost)
                                .controlSize(.small)
                                .accessibilityLabel("Ask \(ref.name)")
                            }
                        }
                    }
                    send
                }
            }
            .padding(6)
            .background(Theme.surface, in: shape)
            .overlay(shape.stroke(focused ? Theme.lineStrong : Theme.line, lineWidth: 1))
            .floatShadow()
            .animation(Motion.quiet(0.16), value: focused)
            if room.replyMode == "mentions" {
                Text("Only the Bots you @mention answer in this room.")
                    .font(.silo(12))
                    .foregroundStyle(Theme.ink3)
                    .padding(.horizontal, 6)
            }
        }
        .padding(.horizontal, 10)
        .padding(.bottom, 8)
        .frame(maxWidth: 760)
        .frame(maxWidth: .infinity)
    }

    private var send: some View {
        Button { post() } label: {
            Image(systemName: "arrow.up")
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(canSend ? Theme.onInk : Theme.ink3)
                .frame(width: 36, height: 36)
                .background(canSend ? Theme.ink : Theme.pressed, in: RoundedRectangle(cornerRadius: 11, style: .continuous))
                .animation(Motion.quiet(0.24), value: canSend)
        }
        .buttonStyle(PressStyle(scale: 0.94))
        .disabled(!canSend)
        .accessibilityLabel("Send message")
    }

    private func post() {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, !busy else { return }
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do {
                _ = try await model.client.postRoomMessage(roomID: room.id, text: text)
                draft = ""
            } catch let failure as SiloError {
                if case .unauthenticated = failure { await model.report(failure) } else { error = failure.errorDescription }
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// Who is in the room and what may be changed about it: its name, who answers, the Bots and people
/// in it, leaving it, and (for whoever made it or a Workspace admin) deleting it.
private struct RoomPanel: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let stream: RoomModel
    @State private var title = ""
    @State private var people: [Silo_V1_SpacePerson] = []
    @State private var error: String?
    @State private var leaving = false

    var body: some View {
        VStack(spacing: 0) {
            SheetHead(title: "In this room", confirm: {
                Button("Done") {
                    rename()
                    dismiss()
                }
                .buttonStyle(.quiet)
            })
            if let room = stream.room {
                content(room)
            } else {
                Spacer()
            }
        }
        .task(id: stream.room?.spaceID) {
            title = stream.room?.title ?? ""
            guard let space = stream.room?.spaceID else { return }
            people = (try? await model.client.listSpacePeople(spaceID: space).people) ?? []
        }
        .confirmSlip($leaving, title: "Leave the room?", message: "You stop hearing it. Someone in it can add you again.", action: "Leave") {
            leave()
        }
    }

    private func content(_ room: Silo_V1_Room) -> some View {
        let me = people.first(where: \.you)?.userID ?? room.people.first(where: \.me)?.userID ?? ""
        let inRoom = Set(room.bots.map(\.botID))
        let roomPeople = room.people.map(\.userID)
        let spaceBots = model.bots.filter { $0.spaceID == room.spaceID }
        let names = Dictionary(spaceBots.map { ($0.id, $0.name) }, uniquingKeysWith: { a, _ in a })
        // A Bot may come in when its manager adds it and everyone here is on it.
        let addBots: [(bot: Silo_V1_Bot, why: String)] = spaceBots
            .filter { $0.role == "manage" && !inRoom.contains($0.id) }
            .map { bot in
                let entry = BotPeople(id: bot.id, people: bot.people.map(\.userID))
                let off = roomPeople.first { !onBot(entry, userID: $0, me: me) }
                return (bot, off.map { who in "\(room.people.first { $0.userID == who }?.email ?? "") is not on it" } ?? "")
            }
        let roomBots = spaceBots.filter { inRoom.contains($0.id) }.map { BotPeople(id: $0.id, people: $0.people.map(\.userID)) }
        let addPeople = eligible(people.map(\.userID).filter { !roomPeople.contains($0) }, bots: roomBots, me: me, names: names)

        return PageScroll(spacing: 18) {
            SiloField(label: "Name", prompt: "Launch plan", text: $title)
                .onSubmit { rename() }
            VStack(alignment: .leading, spacing: 8) {
                SectionLabel(text: "Who answers").padding(.horizontal, 4)
                Segmented(options: [("decide", "Every Bot decides"), ("mentions", "Only who is named")],
                          selection: Binding(get: { room.replyMode == "mentions" ? "mentions" : "decide" }, set: { mode in
                              guard mode != room.replyMode else { return }
                              act { try await model.client.updateRoom(roomID: room.id, replyMode: mode) }
                          }))
                Text(room.replyMode == "mentions"
                     ? "A message wakes only the Bots it @mentions."
                     : "Every Bot hears each message, one after another, and answers only when it has something to add.")
                    .font(.silo(12.5))
                    .foregroundStyle(Theme.ink3)
                    .padding(.horizontal, 4)
                    .fixedSize(horizontal: false, vertical: true)
            }
            PanelSection(title: "Bots") {
                ForEach(room.bots, id: \.botID) { bot in
                    HStack(spacing: 12) {
                        CrestView(index: bot.crest, size: 26, state: bot.working ? .working : .idle)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(bot.name).font(.silo(15, .medium)).foregroundStyle(Theme.ink).lineLimit(1)
                            if !bot.chatID.isEmpty {
                                Button("Open its seat") {
                                    dismiss()
                                    model.open(SiloLink.chat(bot: bot.botID, chat: bot.chatID))
                                }
                                .font(.silo(12.5, .medium))
                                .foregroundStyle(Theme.cobalt)
                                .buttonStyle(.press)
                                .accessibilityHint("The work behind its messages")
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        removeButton("Take \(bot.name) out") {
                            act { try await model.client.removeRoomBot(roomID: room.id, botID: bot.botID) }
                        }
                    }
                    .padding(.horizontal, 14)
                    .frame(minHeight: 52)
                }
            }
            candidates(addBots.map { (key: $0.bot.id, label: $0.bot.name, why: $0.why) }) { id in
                act { try await model.client.addRoomBot(roomID: room.id, botID: id) }
            }
            PanelSection(title: "People") {
                ForEach(room.people, id: \.userID) { person in
                    HStack(spacing: 12) {
                        Initials(email: person.email, size: 26)
                        Text(person.me ? "\(person.email) (you)" : person.email)
                            .font(.silo(15))
                            .foregroundStyle(Theme.ink)
                            .lineLimit(1)
                            .truncationMode(.middle)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        if !person.me && room.canDelete {
                            removeButton("Take \(person.email) out") {
                                act { try await model.client.removeRoomPerson(roomID: room.id, userID: person.userID) }
                            }
                        }
                    }
                    .padding(.horizontal, 14)
                    .frame(minHeight: 48)
                }
            }
            candidates(addPeople.compactMap { c in
                people.first { $0.userID == c.userID }.map { (key: c.userID, label: $0.email, why: c.why.isEmpty ? "" : "Not on \(c.why)") }
            }) { id in
                act { try await model.client.addRoomPerson(roomID: room.id, userID: id) }
            }
            if let error { ErrorLine(text: error) }
            HStack(spacing: 8) {
                Button("Leave the room") { leaving = true }
                    .buttonStyle(.quiet)
                    .controlSize(.small)
                Spacer(minLength: 0)
                if room.canDelete {
                    ArmedButton(title: "Delete the room", small: true) { delete() }
                }
            }
            .padding(.top, 6)
        }
    }

    private func removeButton(_ label: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: "xmark").font(.system(size: 12, weight: .medium))
        }
        .buttonStyle(.glyph(tint: Theme.ink3, side: 32))
        .accessibilityLabel(label)
    }

    /// What may be added, each a press away; one that may not says why and is struck through.
    @ViewBuilder
    private func candidates(_ items: [(key: String, label: String, why: String)], add: @escaping (String) -> Void) -> some View {
        if !items.isEmpty {
            FlowRow(spacing: 6) {
                ForEach(items, id: \.key) { item in
                    let shape = RoundedRectangle(cornerRadius: Theme.Radius.control, style: .continuous)
                    Button { if item.why.isEmpty { add(item.key) } } label: {
                        HStack(spacing: 4) {
                            if item.why.isEmpty { Image(systemName: "plus").font(.system(size: 11, weight: .semibold)) }
                            Text(item.label).lineLimit(1).truncationMode(.middle).strikethrough(!item.why.isEmpty)
                        }
                        .font(.silo(13, .medium))
                        .foregroundStyle(item.why.isEmpty ? Theme.ink2 : Theme.ink3)
                        .padding(.horizontal, 10)
                        .frame(height: 30)
                        .overlay { if item.why.isEmpty { shape.strokeBorder(Theme.lineStrong, lineWidth: 1) } }
                        .contentShape(shape)
                    }
                    .buttonStyle(.press)
                    .accessibilityLabel(item.why.isEmpty ? "Add \(item.label)" : "\(item.label): \(item.why)")
                }
            }
            if items.contains(where: { !$0.why.isEmpty }) {
                Text(items.filter { !$0.why.isEmpty }.map { "\($0.label): \($0.why)" }.joined(separator: "\n"))
                    .font(.silo(12))
                    .foregroundStyle(Theme.ink3)
                    .padding(.horizontal, 4)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private func act(_ change: @escaping () async throws -> Silo_V1_Room?) {
        error = nil
        Task {
            do {
                if let room = try await change() { stream.room = room }
                await RoomDirectory.shared.reload()
            } catch let failure as SiloError {
                if case .unauthenticated = failure { await model.report(failure) } else { error = failure.errorDescription }
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private func rename() {
        guard let room = stream.room else { return }
        let value = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty, value != room.title else {
            title = room.title
            return
        }
        act { try await model.client.updateRoom(roomID: room.id, title: value) }
    }

    private func leave() {
        guard let room = stream.room else { return }
        let me = people.first(where: \.you)?.userID ?? room.people.first(where: \.me)?.userID ?? ""
        Task {
            do {
                _ = try await model.client.removeRoomPerson(roomID: room.id, userID: me)
                dismiss()
                model.openRoom(nil)
                await RoomDirectory.shared.reload()
            } catch {
                self.error = (error as? SiloError)?.errorDescription ?? error.localizedDescription
            }
        }
    }

    private func delete() {
        guard let room = stream.room else { return }
        Task {
            do {
                try await model.client.deleteRoom(roomID: room.id)
                dismiss()
                model.openRoom(nil)
                await RoomDirectory.shared.reload()
            } catch {
                self.error = (error as? SiloError)?.errorDescription ?? error.localizedDescription
            }
        }
    }
}

/// A Bot's reply in its room seat that had nothing to add: nothing was posted, and the marker is
/// no reply to show. While it streams it shows nothing. Web: `renderBlock.tsx`.
struct StayedQuiet: View {
    var body: some View {
        Text("Stayed quiet: nothing to add in the room.")
            .font(.silo(12.5))
            .foregroundStyle(Theme.ink3)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}
