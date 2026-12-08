import Foundation
import Observation
import SiloClient

/// The current Workspace's rooms, as the sidebar lists them: the newest first, each with its Bots,
/// its last line and what is unread. The sidebar asks every five seconds; a room page asks again
/// when it has shown something or changed the room. Web: the `listRooms` query in `room/RoomList.tsx`.
@MainActor
@Observable
final class RoomDirectory {
    static let shared = RoomDirectory()

    private(set) var rooms: [Silo_V1_Room] = []
    /// The Workspace `rooms` are of, and whether they have come.
    private(set) var spaceID = ""
    private(set) var loaded = false

    func load(spaceID: String) async {
        if spaceID != self.spaceID {
            self.spaceID = spaceID
            rooms = []
            loaded = false
        }
        guard !spaceID.isEmpty else { return }
        do {
            let list = try await AppModel.shared.client.listRooms(spaceID: spaceID)
            guard spaceID == self.spaceID else { return }
            rooms = list
            loaded = true
        } catch {
            // A failed poll keeps the list; a signed-out session ends it everywhere.
            if let silo = error as? SiloError, case .unauthenticated = silo { await AppModel.shared.report(error) }
        }
    }

    /// Asks again for the Workspace already listed.
    func reload() async { await load(spaceID: spaceID) }
}

/// One room as it is said: the room (its people, and what each Bot is doing) and its messages, the
/// newest page first, then each one as it is said. A dropped stream reconnects from the last message
/// it had. `gone` is why the room cannot be shown any more (deleted, left, or a Bot in it the caller is
/// no longer on). Web: `room/useRoomStream.ts`.
@MainActor
@Observable
final class RoomModel {
    var room: Silo_V1_Room?
    private(set) var messages: [Silo_V1_RoomMessage] = []
    private(set) var earlier = false
    private(set) var gone: String?
    let roomID: String
    private var task: Task<Void, Never>?

    init(roomID: String) {
        self.roomID = roomID
    }

    func start() {
        guard task == nil else { return }
        task = Task { [weak self] in
            var after: Int64 = 0
            var seen = Set<String>()
            var backoff: Double = 0.8
            while !Task.isCancelled {
                guard let self else { return }
                var failure: SiloError?
                for await item in AppModel.shared.client.streamRoom(roomID: self.roomID, afterSeq: after) {
                    if Task.isCancelled { return }
                    switch item {
                    case .event(let event):
                        backoff = 0.8
                        if event.hasRoom { self.room = event.room }
                        if event.earlier { self.earlier = true }
                        if event.hasBot, var room = self.room {
                            let bot = event.bot
                            room.bots = room.bots.map { $0.botID == bot.botID ? bot : $0 }
                            self.room = room
                        }
                        if event.hasMessage {
                            let m = event.message
                            guard !seen.contains(m.id) else { continue }
                            seen.insert(m.id)
                            if m.seq > after { after = m.seq }
                            self.messages.append(m)
                            self.listAgain()
                        }
                    case .finished(let error):
                        failure = error
                    }
                }
                guard !Task.isCancelled else { return }
                if let failure {
                    switch failure {
                    case .unauthenticated:
                        await AppModel.shared.report(failure)
                        return
                    case .invalidArgument(let message):
                        // Not found or refused: the room is gone or no longer this person's.
                        self.gone = message
                        return
                    case .unavailable, .network:
                        backoff = min(backoff * 2, 8)
                    default:
                        backoff = min(backoff * 2, 30)
                    }
                }
                try? await Task.sleep(for: .seconds(backoff))
            }
        }
    }

    func stop() {
        task?.cancel()
        task = nil
        reload?.cancel()
        reload = nil
    }

    private var reload: Task<Void, Never>?

    /// The sidebar's unread count follows what this page has shown: asked once a replay or a burst
    /// has settled, not once a message.
    private func listAgain() {
        reload?.cancel()
        reload = Task {
            try? await Task.sleep(for: .milliseconds(400))
            guard !Task.isCancelled else { return }
            await RoomDirectory.shared.reload()
        }
    }
}
