import Connect
import Foundation

/// One item from a `StreamRoom` subscription.
public enum SiloRoomEvent: Sendable {
    case event(Silo_V1_RoomEvent)
    case finished(SiloError?)
}

// Typed calls for rooms: a conversation several Bots and people of a Workspace share.
extension SiloClient {
    /// The rooms of a Workspace the caller is in, the newest first.
    public func listRooms(spaceID: String) async throws -> [Silo_V1_Room] {
        try unwrap(await ui.listRooms(request: .with { $0.spaceID = spaceID }, headers: [:])).rooms
    }

    public func createRoom(spaceID: String, title: String, botIDs: [String], userIDs: [String]) async throws -> Silo_V1_Room {
        try unwrap(await ui.createRoom(request: .with {
            $0.spaceID = spaceID
            $0.title = title
            $0.botIds = botIDs
            $0.userIds = userIDs
        }, headers: [:]))
    }

    /// Renames the room, or sets who answers (`decide` or `mentions`); what is nil stays.
    public func updateRoom(roomID: String, title: String? = nil, replyMode: String? = nil) async throws -> Silo_V1_Room {
        try unwrap(await ui.updateRoom(request: .with {
            $0.roomID = roomID
            if let title { $0.title = title }
            if let replyMode { $0.replyMode = replyMode }
        }, headers: [:]))
    }

    public func deleteRoom(roomID: String) async throws {
        _ = try unwrap(await ui.deleteRoom(request: .with { $0.roomID = roomID }, headers: [:]))
    }

    public func addRoomBot(roomID: String, botID: String) async throws -> Silo_V1_Room {
        try unwrap(await ui.addRoomBot(request: .with { $0.roomID = roomID; $0.botID = botID }, headers: [:]))
    }

    public func removeRoomBot(roomID: String, botID: String) async throws -> Silo_V1_Room {
        try unwrap(await ui.removeRoomBot(request: .with { $0.roomID = roomID; $0.botID = botID }, headers: [:]))
    }

    public func addRoomPerson(roomID: String, userID: String) async throws -> Silo_V1_Room {
        try unwrap(await ui.addRoomPerson(request: .with { $0.roomID = roomID; $0.userID = userID }, headers: [:]))
    }

    /// Takes someone out (the caller's own id leaves); the room as it stands, nil when the caller
    /// left it or it is gone.
    public func removeRoomPerson(roomID: String, userID: String) async throws -> Silo_V1_Room? {
        let response = try unwrap(await ui.removeRoomPerson(request: .with { $0.roomID = roomID; $0.userID = userID }, headers: [:]))
        return response.hasRoom ? response.room : nil
    }

    public func postRoomMessage(roomID: String, text: String) async throws -> Silo_V1_RoomMessage {
        try unwrap(await ui.postRoomMessage(request: .with { $0.roomID = roomID; $0.text = text }, headers: [:]))
    }

    /// Stops every Bot's work in the room.
    public func stopRoom(roomID: String) async throws {
        _ = try unwrap(await ui.stopRoom(request: .with { $0.roomID = roomID }, headers: [:]))
    }

    /// Follows a room: the room as it stands, its newest messages (or those after `afterSeq`), then
    /// each message as it is said and each Bot's state as it changes.
    public func streamRoom(roomID: String, afterSeq: Int64) -> AsyncStream<SiloRoomEvent> {
        let stream = ui.streamRoom(headers: [:])
        let request = Silo_V1_StreamRoomRequest.with {
            $0.roomID = roomID
            $0.afterSeq = afterSeq
        }
        return AsyncStream { continuation in
            do {
                try stream.send(request)
            } catch {
                continuation.yield(.finished(.server(error.localizedDescription)))
                continuation.finish()
                return
            }
            let pump = Task {
                for await result in stream.results() {
                    switch result {
                    case .message(let event):
                        continuation.yield(.event(event))
                    case .headers:
                        continue
                    case .complete(let code, let error, _):
                        if code == .ok || code == .canceled {
                            continuation.yield(.finished(nil))
                        } else if let connect = error as? ConnectError {
                            continuation.yield(.finished(.wrap(connect)))
                        } else {
                            continuation.yield(.finished(.wrap(code: code, message: error?.localizedDescription ?? "\(code)")))
                        }
                        continuation.finish()
                        return
                    }
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in
                pump.cancel()
                stream.cancel()
            }
        }
    }
}
