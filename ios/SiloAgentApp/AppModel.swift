import AuthenticationServices
import Foundation
import Observation
import SiloClient

/// App-wide state: session, the Bot list, and the selected conversation's run stream.
@MainActor
@Observable
final class AppModel {
    /// The app's one model, for what starts outside a view: an App Intent, a quick action, a call.
    static let shared = AppModel()

    /// Reads replies aloud, one at a time.
    let readAloud = ReadAloud()

    // Session
    private(set) var user: Silo_V1_User?
    private(set) var restoring = true
    /// Set while the boot `me` call keeps failing because the Control Plane is unreachable.
    private(set) var restoreError: String?
    /// The Control Plane this app talks to; empty until the person connects to one. There is
    /// no default: a guess like localhost only ever works on a developer's simulator.
    var serverURL: String {
        didSet {
            UserDefaults.standard.set(serverURL, forKey: "serverURL")
            client = SiloClient(host: serverURL)
            var state = SiloStore.load()
            state.server = serverURL
            SiloStore.save(state)
        }
    }
    /// What the person types on the welcome step, before it is checked.
    var serverInput = ""
    /// How the connected server lets people sign in; nil until asked.
    private(set) var serverOptions: Silo_V1_AuthOptionsResponse?
    private(set) var checkingServer = false
    var serverError: String?
    var email = ""
    var password = ""
    /// The two-factor code, asked for once the password was accepted.
    var code = ""
    private(set) var needsCode = false
    private(set) var signingIn = false
    var signInError: String?

    // Bots
    private(set) var bots: [Silo_V1_Bot] = []
    private(set) var botsError: String?
    private(set) var startingBotID: String?

    // Chats
    private(set) var chats: [Silo_V1_Chat] = []
    private(set) var events: [Silo_V1_RunEvent] = []
    private(set) var sending = false
    var errorMessage: String?

    // Composer: models, thinking, context, attachments
    private(set) var models: [Silo_V1_ModelOption] = []
    private(set) var defaultModel = ""
    private(set) var voiceEnabled = false
    /// Read aloud is on: voice is on and there is a speech model.
    private(set) var speechEnabled = false
    /// Talk is on: a speech model and speech-to-text.
    private(set) var callEnabled = false
    private(set) var usage: Usage?
    /// Skill artifacts saved this session (the stored event still says pending).
    private(set) var savedSkillPaths = Set<String>()
    private(set) var attachments: [Silo_V1_Attachment] = []
    var attachError: String?

    // Slash commands: the menu, and what the last one said back (with a question to confirm).
    private(set) var commands: [Silo_V1_Command] = []
    var said: Said?

    // A long thread replays its newest turns only: `earlier` says there is more, and
    // `prepended` counts the events of older pages put in front (the fold keeps its ids).
    private(set) var earlier = false
    private(set) var prepended = 0
    private(set) var loadingEarlier = false

    /// Text to put in the composer (an idea pressed on the Dashboard); the composer takes it.
    var composerInsert: String?

    // Subagents and taskboard of the selected lead chat
    private(set) var subagents: [Silo_V1_Subagent] = []
    private(set) var board: [Silo_V1_TaskItem] = []
    /// The chat's background jobs (running first), shown in the tray with the subagents.
    private(set) var jobs: [Silo_V1_Job] = []

    // Approvals (the Bot's "Needs you" queue, oldest first)
    private(set) var approvals: [Silo_V1_Approval] = []
    // Answered here: kept off the list until the server stops listing them, and a poll that set
    // out before an answer is not let back in.
    private var decided = Set<String>()
    private var approvalsAsked = 0

    // Selection
    var selectedBotID: String? {
        didSet { UserDefaults.standard.set(selectedBotID, forKey: "lastBot") }
    }
    /// The open chat; nil is a new chat with no row behind it yet (the first `send` makes it).
    private(set) var selectedChatID: String?
    /// The model and thinking level picked on a new chat; the first `send` carries them.
    private(set) var draftModel = ""
    private(set) var draftThinking = ""
    /// The Bot's page under its top bar and chat tabs: nil is the chat, else the Dashboard, a page
    /// of the rail (Feed, Files, Settings, …). Set it with `open(_:)`.
    private(set) var page: BotRoute?
    /// Pages pushed over that page (a Settings section, a container), so any code can navigate.
    var path: [BotRoute] = []
    /// The Workspace's own page is open in place of the Bot (the sidebar's gear), with what it pushed.
    var workspaceOpen = false
    var spacePath: [BotRoute] = []
    /// A room is open in place of the Bot (the sidebar's Rooms); any other place closes it.
    private(set) var roomID: String?

    // Shell
    #if DEBUG
    var showGallery = false
    #endif
    /// The two sheets at the screen's edges: the sidebar from the left, the Bot's rail from the right.
    var sidebarOpen = false
    var railOpen = false

    private(set) var client: SiloClient
    private var streamTask: Task<Void, Never>?
    private var pollTask: Task<Void, Never>?
    private var loadedBotID: String?
    private var streamingChatID: String?
    // A restore belongs to the server it started on; changing server or signing in retires it.
    private var restoreGeneration = 0

    init() {
        let stored = UserDefaults.standard.string(forKey: "serverURL").flatMap(serverAddress) ?? ""
        serverURL = stored
        client = SiloClient(host: stored)
    }

    var selectedBot: Silo_V1_Bot? {
        guard let selectedBotID else { return nil }
        return bots.first { $0.id == selectedBotID }
    }

    func bot(_ id: String) -> Silo_V1_Bot? { bots.first { $0.id == id } }

    /// Rings the open Bot: in the main chat from the sidebar, in this chat from the composer.
    func call(chat: String = "", screen: Bool = true) {
        guard let bot = selectedBot else { return }
        call(bot: bot, chat: chat, screen: screen)
    }

    /// Rings a Bot in your main chat from the Bot list, opening it first: the call is held there.
    func call(bot: Silo_V1_Bot, chat: String = "", screen: Bool = true) {
        workspaceOpen = false
        roomID = nil
        sidebarOpen = false
        if bot.id != selectedBotID {
            page = nil
            path = []
            selectedBotID = bot.id
        }
        Task { await CallModel.shared.start(.init(id: bot.id, name: bot.name, crest: bot.crest), chat: chat, screen: screen, host: serverURL) }
    }

    var isRunning: Bool { sending || chatBusy(events) }

    var selectedChat: Silo_V1_Chat? {
        guard let selectedChatID else { return nil }
        return chats.first { $0.id == selectedChatID }
    }

    /// The caller's main chat on this Bot: pinned, where the Bot opens and replies land.
    var mainChat: Silo_V1_Chat? { chats.first { $0.main && $0.mine } }

    /// Someone else's chat (or the Bot's own, for a manager): read and stop only.
    /// Someone else's chat, a conversation answering another Bot, or a Bot's seat in a room: read and
    /// stopped here, written elsewhere.
    var readOnly: Bool { selectedChat.map { !$0.mine || !$0.fromBot.isEmpty || !$0.roomID.isEmpty } ?? false }

    /// The model the next turn uses: the chat's override, else the operator default.
    var activeModel: String {
        let chosen = selectedChatID == nil ? draftModel : selectedChat?.model ?? ""
        return chosen.isEmpty ? defaultModel : chosen
    }

    var activeModelOption: Silo_V1_ModelOption? { models.first { $0.id == activeModel } }

    var thinkingLevels: [String] { activeModelOption?.thinkingLevels ?? [] }

    /// The thinking level that will actually be sent (the chat's choice fitted to the model).
    var fittedThinking: String {
        fitThinking(selectedChatID == nil ? draftThinking : selectedChat?.thinking ?? "", thinkingLevels)
    }

    /// The oldest approval paused in the open chat: its slip takes the composer's place.
    var chatApproval: Silo_V1_Approval? {
        let runs = Set(events.map(\.runID).filter { !$0.isEmpty })
        return approvals.first { !$0.runID.isEmpty && runs.contains($0.runID) }
    }

    // MARK: - Session lifecycle

    func restoreSession() async {
        let host = serverURL
        guard !host.isEmpty else {
            restoring = false
            return
        }
        restoring = true
        restoreGeneration += 1
        let mine = restoreGeneration
        defer { if serverURL == host, restoreGeneration == mine { restoring = false } }
        var delay = 1.0
        // Ends when the person picks another server while this one is unreachable, or signs in.
        while !Task.isCancelled && serverURL == host && restoreGeneration == mine {
            do {
                let me = try await client.me()
                guard serverURL == host, restoreGeneration == mine else { return }
                user = me
                restoreError = nil
                await refreshBots()
                pickBot()
                startPolling()
                openPending()
                return
            } catch {
                // Only a real "not signed in" shows the sign-in page; an unreachable Control Plane
                // retries with backoff instead of looking like a sign-out.
                guard restoreGeneration == mine else { return }
                if isUnauthenticated(error) {
                    user = nil
                    restoreError = nil
                    return
                }
                restoreError = describe(error)
                try? await Task.sleep(for: .seconds(delay))
                delay = min(delay * 2, 15)
            }
        }
    }

    /// Back in the foreground: iOS may have dropped the stream while suspended. Reload the Bot
    /// row and approvals and replay the open chat from scratch (dedupe is by event id).
    func resume() async {
        guard user != nil else { return }
        await refreshBots()
        await refreshApprovals()
        if let id = selectedChatID {
            sending = false
            replay(id)
            await refreshSubagents()
        }
    }

    func signIn() async {
        guard !signingIn else { return }
        signingIn = true
        signInError = nil
        defer { signingIn = false }
        guard !serverURL.isEmpty else { return }
        do {
            let outcome = try await client.signIn(
                email: email.trimmingCharacters(in: .whitespaces), password: password,
                code: needsCode ? code.trimmingCharacters(in: .whitespaces) : "")
            guard case .signedIn(let signedIn) = outcome else {
                needsCode = true
                return
            }
            restoreGeneration += 1
            restoring = false
            restoreError = nil
            user = signedIn
            password = ""
            code = ""
            needsCode = false
            await refreshBots()
            pickBot()
            startPolling()
            openPending()
        } catch {
            signInError = describe(error)
        }
    }

    /// Single sign-on: `authenticate` shows the browser sheet at the start address and answers the
    /// `silo://` address the round trip ended at (SwiftUI's `webAuthenticationSession`).
    func signInWithSSO(_ authenticate: (URL) async throws -> URL) async {
        guard !signingIn, !serverURL.isEmpty else { return }
        let verifier = SingleSignOn.verifier()
        guard let start = SingleSignOn.startURL(server: serverURL, verifier: verifier) else { return }
        signingIn = true
        signInError = nil
        defer { signingIn = false }
        let host = serverURL
        do {
            let back = try await authenticate(start)
            guard serverURL == host else { return }
            switch SingleSignOn.outcome(back) {
            case .failed(let words):
                signInError = words
            case .ticket(let ticket):
                let signedIn = try await client.redeemSignInTicket(ticket: ticket, verifier: verifier)
                restoreGeneration += 1
                restoring = false
                restoreError = nil
                user = signedIn
                await refreshBots()
                pickBot()
                startPolling()
                openPending()
            }
        } catch let error as ASWebAuthenticationSessionError where error.code == .canceledLogin {
            // Closing the sheet is not a failure.
        } catch {
            signInError = describe(error)
        }
    }

    /// After an account change (email, password, two-factor) the server answers the fresh user.
    func applyUser(_ fresh: Silo_V1_User) { user = fresh }

    /// Back from the code step to email and password.
    func cancelCode() {
        needsCode = false
        code = ""
        password = ""
        signInError = nil
    }

    func signOut() async {
        try? await client.signOut()
        SiloStore.save(SharedState())
        PhoneWatchLink.shared.push()
        CallModel.shared.hangUp()
        stopStream()
        stopPolling()
        loading?.cancel()
        loading = nil
        SiloSceneDelegate.pending = nil
        user = nil
        bots = []
        botsError = nil
        chats = []
        events = []
        sending = false
        approvals = []
        decided = []
        approvalsAsked += 1
        subagents = []
        board = []
        jobs = []
        attachments = []
        said = nil
        usage = nil
        commands = []
        resetPaging()
        needsCode = false
        code = ""
        selectedBotID = nil
        selectedChatID = nil
        page = nil
        path = []
        workspaceOpen = false
        spacePath = []
        roomID = nil
        sidebarOpen = false
        railOpen = false
        loadedBotID = nil
        streamingChatID = nil
    }

    // MARK: - Bots

    func refreshBots() async {
        do {
            bots = try await client.listBots()
            botsError = nil
        } catch {
            if isUnauthenticated(error) { await signOut() } else { botsError = describe(error) }
        }
    }

    /// The Bot the app opens on: the last one used, else the first, in the Workspace last used.
    /// None when that Workspace has no Bot of the user's (the root shows the Workspace page).
    func pickBot() {
        guard selectedBotID == nil || !bots.contains(where: { $0.id == selectedBotID }) else { return }
        let last = UserDefaults.standard.string(forKey: "lastBot")
        let space = UserDefaults.standard.string(forKey: SpaceModel.lastSpaceKey)
        let mine = space == nil ? bots : bots.filter { $0.spaceID == space }
        selectedBotID = mine.first { $0.id == last }?.id ?? mine.first?.id
    }

    private var loading: Task<Void, Never>?

    /// Loads a Bot's chats and opens the last chat used with it, else a new one.
    func chooseBot(_ id: String?) async {
        guard let id else {
            // A Workspace with none of your Bots: nothing stays open from the last one.
            if loadedBotID != nil {
                stopStream()
                streamingChatID = nil
                loadedBotID = nil
                selectedChatID = nil
                chats = []
                events = []
                approvals = []
                page = nil
                path = []
            }
            return
        }
        // Whoever is loading it is not done: a link lands only once they are.
        guard id != loadedBotID else {
            await loading?.value
            return
        }
        page = nil
        path = []
        approvals = []
        usage = nil
        said = nil
        commands = []
        subagents = []
        board = []
        jobs = []
        attachments = []
        stopStream()
        streamingChatID = nil
        loadedBotID = id
        selectedChatID = nil
        chats = []
        events = []
        let load = Task { await loadBot(id) }
        loading = load
        await load.value
    }

    private func loadBot(_ id: String) async {
        do {
            let list = try await client.listChats(botID: id)
            // Another Bot was picked meanwhile: these chats are not its.
            guard id == loadedBotID, id == selectedBotID else { return }
            chats = list
        } catch {
            if isUnauthenticated(error) { await signOut() } else { errorMessage = describe(error) }
        }
        guard id == loadedBotID, id == selectedBotID else { return }
        // The last chat used here, else the main chat, as the web opens a Bot on it.
        let last = UserDefaults.standard.string(forKey: Self.lastChatKey(id))
        if let last, chats.contains(where: { $0.id == last }) {
            selectChat(last)
        } else if let main = mainChat {
            selectChat(main.id)
        } else {
            startDraft()
        }
        await refreshApprovals()
        await loadModels(botID: id)
        commands = (try? await client.listCommands(botID: id)) ?? []
    }

    /// Opens the main chat (or a new one, on a server too old to have one).
    func showMainChat() {
        if let main = mainChat { showChat(main.id) } else { newChat() }
    }

    private static func lastChatKey(_ botID: String) -> String { "lastChat.\(botID)" }

    func createBot(name: String, crest: Int32, description: String) async throws -> Silo_V1_Bot {
        let bot = try await client.createBot(name: name, crest: crest, description: description)
        await refreshBots()
        return bot
    }

    func startBot() async {
        guard let botID = selectedBotID else { return }
        startingBotID = botID
        defer { startingBotID = nil }
        do {
            _ = try await client.startBot(botID)
        } catch {
            errorMessage = describe(error)
        }
        await refreshBots()
    }

    func stopBot() async {
        guard let botID = selectedBotID else { return }
        do {
            _ = try await client.stopBot(botID)
        } catch {
            errorMessage = describe(error)
        }
        await refreshBots()
    }

    // MARK: - Subagents and taskboard

    func refreshSubagents() async {
        guard let botID = selectedBotID, let chatID = selectedChatID else { return }
        async let items = try? client.getTaskboard(botID: botID, chatID: chatID)
        async let agents = try? client.listSubagents(botID: botID, chatID: chatID)
        async let chatJobs = try? client.listJobs(botID: botID, chatID: chatID)
        let (newItems, newAgents, newJobs) = await (items, agents, chatJobs)
        guard chatID == selectedChatID else { return }
        if let newItems { board = newItems }
        if let newAgents { subagents = newAgents }
        if let newJobs { jobs = newJobs }
    }

    func stopJob(_ id: String) async {
        guard let botID = selectedBotID else { return }
        do {
            try await client.stopJob(botID: botID, id: id)
        } catch {
            errorMessage = describe(error)
        }
        await refreshSubagents()
    }

    func jobLog(_ id: String) async -> Silo_V1_GetJobLogResponse? {
        guard let botID = selectedBotID else { return nil }
        return try? await client.jobLog(botID: botID, id: id)
    }

    /// The chat's last reply failed and nothing has cleared it since: Retry can answer it again.
    var replyFailed: Bool { selectedChatID != nil && !readOnly && !sending && lastReplyFailed(events) }

    /// Answers the chat again after its last reply failed. Writes no message: the run's
    /// `retrying` event makes the chat busy.
    func retry() async {
        guard let botID = selectedBotID, let chatID = selectedChatID else { return }
        errorMessage = nil
        sending = true
        do {
            try await client.retryRun(botID: botID, chatID: chatID)
        } catch {
            if chatID == selectedChatID { sending = chatBusy(events) }
            errorMessage = describe(error)
        }
    }

    func stopSubagent(_ id: String) async {
        guard let botID = selectedBotID else { return }
        do {
            try await client.stopSubagent(botID: botID, id: id)
        } catch {
            errorMessage = describe(error)
        }
        await refreshSubagents()
    }

    func stopAllSubagents() async {
        for agent in subagents where agent.running { await stopSubagent(agent.id) }
    }

    func clearBoard() async {
        guard let botID = selectedBotID, let chatID = selectedChatID else { return }
        do {
            try await client.clearTaskboard(botID: botID, chatID: chatID)
        } catch {
            errorMessage = describe(error)
        }
        await refreshSubagents()
    }

    /// Runs paused on an approval, so the tray can mark those subagents "needs you".
    var waitingRunIDs: Set<String> { Set(approvals.map(\.runID).filter { !$0.isEmpty }) }

    /// Opens a chat created elsewhere (a Feed quote, a branch): list it and show its thread.
    func openChat(_ chat: Silo_V1_Chat) {
        chats.removeAll { $0.id == chat.id }
        chats.insert(chat, at: 0)
        showChat(chat.id)
    }

    /// Back to the chat (closing any page over it) with this conversation open.
    func showChat(_ id: String) {
        toChat()
        selectChat(id)
    }

    /// Opens a page of the open Bot in the chat's place, as the rail and the Dashboard tab do.
    func open(_ route: BotRoute) {
        workspaceOpen = false
        roomID = nil
        sidebarOpen = false
        railOpen = false
        page = route
        path = []
    }

    /// Opens a Bot from the sidebar where it opens: the last chat used with it, else its main chat.
    /// The open one goes back to its chat.
    func openBot(_ id: String) {
        sidebarOpen = false
        workspaceOpen = false
        roomID = nil
        if id == selectedBotID {
            page = nil
            path = []
        } else {
            selectedBotID = id
        }
    }

    /// The Workspace's page in place of the Bot, as the sidebar's gear opens it.
    func openWorkspace() {
        sidebarOpen = false
        railOpen = false
        spacePath = []
        roomID = nil
        workspaceOpen = true
    }

    /// A room in place of the Bot, as the sidebar's Rooms open it; nil closes it.
    func openRoom(_ id: String?) {
        sidebarOpen = false
        railOpen = false
        workspaceOpen = false
        roomID = id
    }

    private func toChat() {
        workspaceOpen = false
        roomID = nil
        sidebarOpen = false
        railOpen = false
        page = nil
        path = []
    }

    /// After `DeleteBot`: drop the row and open another Bot.
    func botDeleted(_ id: String) async {
        stopStream()
        streamingChatID = nil
        selectedBotID = nil
        selectedChatID = nil
        loadedBotID = nil
        page = nil
        path = []
        chats = []
        events = []
        await refreshBots()
        pickBot()
    }

    /// Replaces the Bot row (after an edit) so the header and lists update without waiting for the poll.
    func applyBot(_ bot: Silo_V1_Bot) {
        if let index = bots.firstIndex(where: { $0.id == bot.id }) { bots[index] = bot }
    }

    // MARK: - Chat and message actions

    func renameChat(_ id: String, title: String) async {
        guard let botID = selectedBotID else { return }
        let clean = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        do {
            replaceChat(try await client.renameChat(botID: botID, chatID: id, title: clean))
        } catch {
            errorMessage = describe(error)
        }
    }

    /// Closes a chat (puts it away; nothing is deleted) or brings it back. The list shows it at once
    /// and takes the server's row when it comes.
    func hideChat(_ id: String, hidden: Bool) async {
        guard let botID = selectedBotID, let current = chats.first(where: { $0.id == id }), current.hidden != hidden else { return }
        var moved = current
        moved.hidden = hidden
        replaceChat(moved)
        do {
            replaceChat(try await client.setChatHidden(botID: botID, chatID: id, hidden: hidden))
        } catch {
            replaceChat(current)
            errorMessage = describe(error)
        }
    }

    func deleteChat(_ id: String) async {
        guard let botID = selectedBotID else { return }
        do {
            try await client.deleteChat(botID: botID, chatID: id)
            chats.removeAll { $0.id == id }
            if selectedChatID == id {
                if let main = mainChat { selectChat(main.id) } else { startDraft() }
            }
        } catch {
            errorMessage = describe(error)
        }
    }

    func editMessage(eventID: String, text: String) async {
        guard let botID = selectedBotID, let chatID = selectedChatID else { return }
        do {
            try await client.editMessage(botID: botID, chatID: chatID, eventID: eventID, text: text)
        } catch {
            errorMessage = describe(error)
        }
    }

    func deleteMessage(eventID: String) async {
        guard let botID = selectedBotID, let chatID = selectedChatID else { return }
        do {
            try await client.deleteMessage(botID: botID, chatID: chatID, eventID: eventID)
        } catch {
            errorMessage = describe(error)
        }
    }

    /// Branch a new chat from the context before this message and open it.
    func diverge(eventID: String) async {
        guard let botID = selectedBotID, let chatID = selectedChatID else { return }
        do {
            openChat(try await client.divergeChat(botID: botID, chatID: chatID, eventID: eventID))
        } catch {
            errorMessage = describe(error)
        }
    }

    // MARK: - Composer

    func loadModels(botID: String) async {
        guard let list = try? await client.listModels(botID: botID), botID == selectedBotID else { return }
        models = list.models
        defaultModel = list.defaultModel
        voiceEnabled = list.voiceEnabled
        speechEnabled = list.speechEnabled
        callEnabled = list.callEnabled
    }

    /// Transcribes one dictation take; nil on failure (the message is in `errorMessage`).
    func transcribe(_ audio: Data) async -> String? {
        guard let botID = selectedBotID else { return nil }
        do {
            return try await client.transcribe(botID: botID, audio: audio, mime: "audio/mp4")
        } catch {
            errorMessage = describe(error)
            return nil
        }
    }

    /// Downloads an artifact to a temp file for preview/sharing.
    func fetchArtifact(_ artifact: ArtifactInfo) async -> URL? {
        guard let botID = selectedBotID else { return nil }
        do {
            let data: Data
            if let route = artifact.downloadPath(botID: botID) {
                data = try await client.download(path: route)
            } else {
                let file = try await client.readFile(botID: botID, path: artifact.path)
                data = file.data.isEmpty ? Data(file.content.utf8) : file.data
            }
            return try writeTemp(data, name: artifact.downloadName)
        } catch {
            errorMessage = describe(error)
            return nil
        }
    }

    /// Downloads one version of a listed artifact for preview/sharing.
    func fetchArtifact(_ item: Silo_V1_ArtifactItem, version: Silo_V1_ArtifactVersion) async -> URL? {
        guard let botID = selectedBotID else { return nil }
        do {
            let data = try await client.download(path: artifactDownloadPath(botID: botID, artifactID: item.id, version: Int(version.n)))
            let base = version.name.isEmpty ? (item.path.split(separator: "/").last.map(String.init) ?? "artifact") : version.name
            return try writeTemp(data, name: version.kind == "tree" ? base + ".zip" : base)
        } catch {
            errorMessage = describe(error)
            return nil
        }
    }

    /// A fresh temp directory per file, so two previews of the same name never collide.
    func writeTemp(_ data: Data, name: String) throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let url = dir.appendingPathComponent(name.replacingOccurrences(of: "/", with: "_"))
        try data.write(to: url)
        return url
    }

    /// Copies a pending skill directory into the personal library; the card turns "saved".
    func saveSkill(_ artifact: ArtifactInfo, runID: String) async {
        guard let botID = selectedBotID else { return }
        do {
            // The pinned version the card shows, as the web saves it.
            _ = try await client.saveSkill(botID: botID, artifactID: artifact.artifactID, version: Int32(artifact.version),
                                           path: artifact.path, runID: runID)
            savedSkillPaths.insert(artifact.path)
        } catch {
            errorMessage = describe(error)
        }
    }

    func setModel(_ model: String) async {
        guard let botID = selectedBotID else { return }
        guard let chatID = selectedChatID else {
            draftModel = model
            return
        }
        do {
            replaceChat(try await client.setChatModel(botID: botID, chatID: chatID, model: model))
        } catch {
            errorMessage = describe(error)
        }
    }

    func setThinking(_ level: String) async {
        guard let botID = selectedBotID else { return }
        guard let chatID = selectedChatID else {
            draftThinking = level
            return
        }
        do {
            replaceChat(try await client.setChatThinking(botID: botID, chatID: chatID, thinking: level))
        } catch {
            errorMessage = describe(error)
        }
    }

    func compact() async {
        guard let botID = selectedBotID, let chatID = selectedChatID, !isRunning else { return }
        do {
            try await client.compactChat(botID: botID, chatID: chatID)
        } catch {
            errorMessage = describe(error)
        }
    }

    func collectMemories() async {
        guard let botID = selectedBotID, let chatID = selectedChatID else { return }
        do {
            try await client.collectMemories(botID: botID, chatID: chatID)
        } catch {
            errorMessage = describe(error)
        }
    }

    /// Uploads to `tmp/<name>` on the Bot's workspace (input only; wiped on container start).
    func attach(name: String, data: Data) async {
        guard let botID = selectedBotID else { return }
        attachError = nil
        guard selectedBot?.machine == "online" else {
            attachError = "Start the Bot to attach files."
            return
        }
        guard data.count <= 50 << 20 else {
            attachError = "\(name) is larger than 50 MB"
            return
        }
        let safe = name.replacingOccurrences(of: "/", with: "_")
        let path = "tmp/\(safe)"
        do {
            try await client.putFile(botID: botID, path: path, data: data)
            var item = Silo_V1_Attachment()
            item.name = safe
            item.path = path
            item.size = Int64(data.count)
            attachments.removeAll { $0.path == path }
            attachments.append(item)
        } catch {
            attachError = describe(error)
        }
    }

    func removeAttachment(_ path: String) {
        attachments.removeAll { $0.path == path }
    }

    private func replaceChat(_ chat: Silo_V1_Chat) {
        if let index = chats.firstIndex(where: { $0.id == chat.id }) { chats[index] = chat }
    }

    // MARK: - Approvals

    func refreshApprovals() async {
        guard let botID = selectedBotID else { return }
        approvalsAsked += 1
        let mine = approvalsAsked
        do {
            let list = try await client.listApprovals(botID: botID)
            // A newer ask, or an answer given meanwhile, knows better than this one.
            guard botID == selectedBotID, mine == approvalsAsked else { return }
            decided.formIntersection(list.map(\.id))
            approvals = list.filter { !decided.contains($0.id) }
        } catch {
            if isUnauthenticated(error) { await signOut() }
        }
    }

    /// `decision`: `allow_once`, `always`, `deny`, or `auto` (set the rule to Auto, allow this one).
    func decide(_ approval: Silo_V1_Approval, _ decision: String) async {
        // Off the list at once, and a poll already on its way cannot put it back.
        decided.insert(approval.id)
        approvalsAsked += 1
        approvals.removeAll { $0.id == approval.id }
        do {
            // The answer first: a rule changed for an answer that failed would stay changed.
            try await answer(approval.id, decision == "auto" ? "allow_once" : decision)
            if decision == "auto" {
                try await client.setRule(botID: approval.botID, connector: approval.connector, action: approval.action, decision: "auto")
            }
        } catch {
            errorMessage = describe(error)
        }
        await refreshApprovals()
        await refreshBots()
    }

    // An approval someone answered first (here, on the web, a notification) is settled, not failed.
    private func answer(_ id: String, _ decision: String) async throws {
        do {
            try await client.decideApproval(id: id, decision: decision)
        } catch SiloError.precondition {
            return
        } catch {
            decided.remove(id)
            throw error
        }
    }

    // MARK: - Chats and runs

    /// A new chat: an empty thread and a working composer, no row until the first message.
    func newChat() {
        toChat()
        startDraft()
    }

    private func startDraft() {
        stopStream()
        streamingChatID = nil
        selectedChatID = nil
        events = []
        usage = nil
        subagents = []
        board = []
        jobs = []
        attachments = []
        sending = false
        said = nil
        resetPaging()
        draftModel = ""
        draftThinking = ""
        if let botID = selectedBotID { UserDefaults.standard.removeObject(forKey: Self.lastChatKey(botID)) }
    }

    func selectChat(_ id: String) {
        guard id != streamingChatID else { return }
        if let botID = selectedBotID { UserDefaults.standard.set(id, forKey: Self.lastChatKey(botID)) }
        selectedChatID = id
        events = []
        usage = nil
        subagents = []
        board = []
        jobs = []
        sending = false
        said = nil
        resetPaging()
        startStream(for: id)
        Task { await refreshSubagents() }
    }

    /// Sends a message, or runs a slash command (`/clear`, `/wipe`, …) when the text is one.
    /// Returns false when the text should go back in the composer (a refused command).
    @discardableResult
    func send(_ text: String, confirmed: Bool = false) async -> Bool {
        guard let botID = selectedBotID else { return true }
        let message = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !message.isEmpty || !attachments.isEmpty else { return true }
        let command = looksLikeCommand(message, attachments: attachments.count)
        errorMessage = nil
        said = nil
        if !command { sending = true }
        let chatID = selectedChatID
        let files = Set(attachments.map(\.path))
        do {
            let fresh = chatID == nil
            // With no chat the server makes one and starts the run in one call.
            let sent = try await client.send(botID: botID, chatID: chatID ?? "", text: message,
                                             attachments: command ? [] : attachments, newChat: fresh,
                                             model: fresh ? draftModel : "", thinking: fresh ? draftThinking : "",
                                             confirmed: confirmed)
            if !sent.command.isEmpty {
                await afterCommand(sent, typed: message)
                return true
            }
            // Only what went: anything attached since stays for the next message.
            if botID == selectedBotID { attachments.removeAll { files.contains($0.path) } }
            if fresh {
                guard botID == selectedBotID, selectedChatID == nil else { return true }
                await refreshChats()
                selectChat(sent.chatID)
            } else if botID != selectedBotID || selectedChatID != chatID {
                // Another chat is open now: what is sending there is not this.
                return true
            }
            ran(sent.runID)
            await refreshChats()
            await refreshBots()
            return true
        } catch {
            if botID == selectedBotID, selectedChatID == chatID { sending = false }
            if isUnauthenticated(error) {
                await signOut()
                return true
            }
            // A refused command is the answer to it: shown where it was typed, the text back to fix.
            if command {
                said = Said(text: describe(error))
                return false
            }
            errorMessage = describe(error)
            return true
        }
    }

    /// Shows what a command did, asks what it asks, and follows it where it leads.
    private func afterCommand(_ response: Silo_V1_SendResponse, typed: String) async {
        if !response.confirm.isEmpty {
            said = Said(text: commandConfirm(response), confirmLabel: response.command == "wipe" ? "Wipe" : "Confirm", typed: typed)
            return
        }
        if response.command == "help" {
            said = Said(text: commands.map { "/\($0.name)\($0.args.isEmpty ? "" : " " + $0.args) — \($0.summary)" }.joined(separator: "\n"))
            return
        }
        if response.newChat {
            newChat()
            return
        }
        await refreshChats()
        await refreshBots()
        if !response.chatID.isEmpty && response.chatID != selectedChatID {
            showChat(response.chatID)
            return
        }
        if !response.runID.isEmpty { ran(response.runID) }
        if response.command == "wipe", let id = selectedChatID { replay(id) }
        let text = commandSaid(response)
        if !text.isEmpty { said = Said(text: text) }
    }

    // A run was started: it is sending, unless the stream already brought its end, which can beat
    // the answer to `send`.
    private func ran(_ runID: String) {
        let over = !runID.isEmpty && events.contains { $0.runID == runID && $0.kind == "done" }
        sending = over ? chatBusy(events) : true
    }

    /// Re-sends a command that asked first.
    func confirmSaid() async {
        guard let typed = said?.typed else { return }
        said = nil
        await send(typed, confirmed: true)
    }

    // MARK: - Cards and offers in the thread

    /// Answers a question card shown in this chat: the answer is the owner's next turn here.
    func answerCard(_ card: Silo_V1_DashboardCard, valuesJSON: String, note: String) async -> Bool {
        guard let botID = selectedBotID else { return false }
        do {
            let out = try await client.submitDashboardCard(botID: botID, id: card.id, valuesJSON: valuesJSON, note: note)
            if out.hasChat, !out.chat.id.isEmpty, out.chat.id != selectedChatID { openChat(out.chat) }
            await refreshBots()
            return true
        } catch {
            await report(error)
            return false
        }
    }

    /// Puts a question card away; in a chat that tells the Bot "not now".
    func dismissCard(_ card: Silo_V1_DashboardCard) async {
        guard let botID = selectedBotID else { return }
        do {
            try await client.dismissDashboardCard(botID: botID, id: card.id, suppressKind: false)
            await refreshBots()
        } catch {
            await report(error)
        }
    }

    /// Answers a setup offer: `done` once it was set up, `skipped` for Not now (`rest` skips the
    /// other open offers of that turn too).
    func resolveOffer(_ offer: Silo_V1_SetupOffer, outcome: String, rest: Bool = false) async {
        guard let botID = selectedBotID else { return }
        do {
            _ = try await client.resolveSetupOffer(botID: botID, id: offer.id, outcome: outcome, rest: rest)
        } catch {
            await report(error)
        }
    }

    // MARK: - Older pages

    /// Puts the page before the oldest loaded event in front of the thread.
    func loadEarlier() async {
        guard let botID = selectedBotID, let chatID = selectedChatID, let before = events.first?.id,
              !before.isEmpty, !loadingEarlier else { return }
        loadingEarlier = true
        defer { loadingEarlier = false }
        do {
            let page = try await client.listChatEvents(botID: botID, chatID: chatID, beforeEventID: before)
            guard chatID == selectedChatID, events.first?.id == before else { return }
            events.insert(contentsOf: page.events, at: 0)
            prepended += page.events.count
            earlier = page.more
        } catch {
            // The anchor went (a wipe or an edit elsewhere): start over.
            replay(chatID)
        }
    }

    private func resetPaging() {
        earlier = false
        prepended = 0
    }

    /// Replays a chat from scratch.
    private func replay(_ chatID: String) {
        events = []
        usage = nil
        resetPaging()
        startStream(for: chatID)
    }

    func stopRun() async {
        guard let botID = selectedBotID, let chatID = selectedChatID else { return }
        do {
            try await client.stopRun(botID: botID, chatID: chatID)
        } catch {
            errorMessage = describe(error)
        }
    }

    func refreshChats() async {
        guard let botID = selectedBotID, let list = try? await client.listChats(botID: botID),
              botID == selectedBotID, botID == loadedBotID else { return }
        chats = list
    }

    // MARK: - Stream

    private func startStream(for chatID: String) {
        stopStream()
        guard let botID = selectedBotID else { return }
        streamingChatID = chatID
        streamTask = Task { [weak self] in
            var after = ""
            var seen = Set<String>()
            var delay = 0.8
            while !Task.isCancelled {
                guard let self else { return }
                streamLoop: for await item in self.client.streamRun(botID: botID, chatID: chatID, afterEventID: after) {
                    if Task.isCancelled { return }
                    switch item {
                    case .event(let event):
                        delay = 0.8
                        if event.kind == "reset" {
                            // History was truncated by an edit/delete; replay from scratch.
                            self.events = []
                            self.sending = false
                            self.usage = nil
                            self.resetPaging()
                            after = ""
                            seen.removeAll()
                            break streamLoop
                        }
                        if !event.id.isEmpty {
                            if seen.contains(event.id) { continue }
                            seen.insert(event.id)
                            after = event.id
                        }
                        // The end of the replay (synced) draws nothing.
                        if event.kind == "synced" { continue }
                        if event.kind == "earlier" {
                            self.earlier = true
                            continue
                        }
                        if event.kind == "board" || event.kind == "subagents" || event.kind == "jobs" {
                            await self.refreshSubagents()
                            continue
                        }
                        if event.kind == "usage", let usage = Usage(eventBody: event.body) { self.usage = usage }
                        // Live events carry no time; the arrival stands in, so a running row has a clock.
                        var event = event
                        if event.createdAt.isEmpty { event.createdAt = Date().formatted(.iso8601) }
                        self.events.append(event)
                        self.sending = chatBusy(self.events)
                        if event.kind == "approval" {
                            await self.refreshApprovals()
                        }
                        if event.kind == "done" || event.kind == "chat_title" {
                            await self.refreshChats()
                        }
                        if event.kind == "card" || event.kind == "card_state" {
                            await self.refreshBots()
                        }
                    case .finished(let error):
                        guard let error else { break }
                        switch error {
                        case .unauthenticated:
                            await self.signOut()
                            return
                        case .invalidArgument, .precondition:
                            // Gone or not this person's (NotFound, PermissionDenied): asking again
                            // will not change that.
                            guard self.streamingChatID == chatID else { return }
                            // Opening the chat again tries again.
                            self.streamingChatID = nil
                            self.sending = false
                            self.errorMessage = error.errorDescription
                            return
                        default:
                            break
                        }
                    }
                }
                guard !Task.isCancelled else { return }
                try? await Task.sleep(for: .seconds(delay))
                delay = min(delay * 2, 15)
            }
        }
    }

    private func stopStream() {
        streamTask?.cancel()
        streamTask = nil
    }

    // MARK: - Polling

    private func startPolling() {
        stopPolling()
        pollTask = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(4))
                guard let self, !Task.isCancelled else { return }
                await self.refreshBots()
                await self.refreshApprovals()
                if self.subagents.contains(where: \.running) || self.jobs.contains(where: { jobRunning($0.state) }) { await self.refreshSubagents() }
            }
        }
    }

    private func stopPolling() {
        pollTask?.cancel()
        pollTask = nil
    }

    // MARK: - Server

    /// Checks the typed address answers as a Silo before anyone types a password into it.
    func connect() async {
        guard !checkingServer else { return }
        serverError = nil
        guard let address = serverAddress(serverInput) else {
            serverError = "That does not look like a server address."
            return
        }
        checkingServer = true
        defer { checkingServer = false }
        do {
            let options = try await SiloClient(host: address).authOptions()
            serverURL = address
            serverOptions = options
            signInError = nil
        } catch {
            serverError = "Could not reach Silo at \(serverLabel(address)). Check the address, and that this phone can reach that network."
        }
    }

    /// Asks a remembered server how it signs people in (for the sign-in step after a sign-out).
    func loadServerOptions() async {
        guard !serverURL.isEmpty, serverOptions == nil else { return }
        let host = serverURL
        if let options = try? await client.authOptions(), serverURL == host { serverOptions = options }
    }

    /// Back to the welcome step with the current address ready to edit.
    func changeServer() {
        if !serverURL.isEmpty { serverInput = serverLabel(serverURL) }
        serverURL = ""
        serverOptions = nil
        serverError = nil
        signInError = nil
        restoreError = nil
        restoring = false
        restoreGeneration += 1
        // A link that came in for the last server is not for the next one.
        SiloSceneDelegate.pending = nil
        cancelCode()
    }

    // MARK: - Helpers

    private func isUnauthenticated(_ error: Error) -> Bool {
        if let silo = error as? SiloError, case .unauthenticated = silo { return true }
        return false
    }

    /// Surfaces a page's failure as the banner; a signed-out session ends the session instead.
    func report(_ error: Error) async {
        if isUnauthenticated(error) { await signOut() } else { errorMessage = describe(error) }
    }

    private func describe(_ error: Error) -> String {
        (error as? SiloError)?.errorDescription ?? error.localizedDescription
    }
}

/// What a slash command said back, shown above the composer. A command that destroys something
/// asks first: `typed` is sent again with `confirmed` when the owner presses `confirmLabel`.
struct Said: Equatable {
    var text: String
    var confirmLabel: String?
    var typed: String?
}
