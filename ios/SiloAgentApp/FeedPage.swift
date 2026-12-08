import SiloClient
import SwiftUI

/// What the Bot posted with `feed`: a journal, newest first, one sheet per day, every post readable
/// where it stands (a long one cut until asked for). It is not a conversation: a post is read here
/// and taken to a chat (the main one, or one of its own) to be talked about, and its source line
/// leads back to the automation or chat that posted it. Opening the Feed marks everything read; what
/// was unread keeps its dot for this visit and is shown whole. The chips narrow by source, the field
/// by words. The logic is `FeedView`, the web's `feedView.ts`.
struct FeedPage: View {
    @Environment(AppModel.self) private var model
    @State private var posts: [Silo_V1_FeedPost] = []
    @State private var loaded = false
    /// What was unread when it came in: opening the Feed reads it, and the dot stays for the visit.
    @State private var fresh: Set<String> = []
    /// Long posts shown whole.
    @State private var open: Set<String> = []
    @State private var arrived: Set<String> = []
    @State private var filter: FeedView.Filter = .all
    @State private var query = ""
    @State private var limit = FeedView.page
    @State private var quoting = ""
    @State private var quoted = 0
    /// The automation a post's source line opened, pushed as its log.
    @State private var automation: Silo_V1_Automation?

    private var manager: Bool { model.selectedBot?.role == "manage" }
    private var sources: [FeedView.Chip] { FeedView.chips(posts) }
    /// A chip whose last post was deleted is no longer offered: fall back to All.
    private var picked: FeedView.Filter { sources.contains { $0.filter == filter } ? filter : .all }
    private var shown: [Silo_V1_FeedPost] { posts.filter { FeedView.shows(picked, $0) && FeedView.matches($0, query: query) } }
    private var narrowed: Bool { picked != .all || !query.trimmingCharacters(in: .whitespaces).isEmpty }

    var body: some View {
        PageScroll(spacing: 14) {
            Text("What \(model.selectedBot?.name ?? "the Bot") reported from work you were not watching. Discuss a post to take it up in a chat.")
                .font(.silo(13.5))
                .foregroundStyle(Theme.ink2)
                .fixedSize(horizontal: false, vertical: true)
            if !posts.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    SearchBox(prompt: "Search the Feed", text: $query) {}
                    if !sources.isEmpty {
                        FilterChips(options: sources.map { chip in
                            (value: chip.filter, label: chip.filter == .all ? chip.label : "\(chip.label) (\(chip.count))")
                        }, selection: Binding(get: { picked }, set: { filter = $0 }))
                    }
                }
            }
            if !loaded {
                SkeletonRows(count: 3, height: 120)
            } else if posts.isEmpty {
                EmptyWell(symbol: "tray", title: "No posts yet",
                          message: "\(model.selectedBot?.name ?? "The Bot") posts here what an automation found, what it finished in the background, and news that needs no answer.")
            } else if shown.isEmpty {
                EmptyWell(title: "Nothing matches.") {
                    if narrowed {
                        Button("Show all") {
                            query = ""
                            filter = .all
                        }
                        .buttonStyle(.ghost(tint: Theme.cobalt))
                        .controlSize(.small)
                    }
                }
            } else {
                journal
            }
        }
        .pageActions {
            if !posts.isEmpty { Chip(text: "\(posts.count)").padding(.trailing, 10) }
        }
        .sensoryFeedback(.success, trigger: quoted)
        .refreshable { await load() }
        .onChange(of: filter) { limit = FeedView.page }
        .onChange(of: query) { limit = FeedView.page }
        // A post that lands while the Feed is open moves the polled unread count: load it and read it.
        .onChange(of: model.selectedBot?.feedUnread ?? 0) { _, unread in
            if unread > 0 && loaded { Task { await load() } }
        }
        .task(id: model.selectedBotID) {
            fresh = []
            open = []
            filter = .all
            query = ""
            limit = FeedView.page
            loaded = false
            await load()
        }
        .navigationDestination(item: $automation) { item in AutomationLog(automation: item) }
    }

    /// The shown posts, as many as `limit`, one sheet per day, then the way to older ones.
    @ViewBuilder private var journal: some View {
        let list = shown
        let older = list.count - min(list.count, limit)
        ForEach(FeedView.byDay(Array(list.prefix(limit)))) { day in
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 8) {
                    SectionLabel(text: FeedView.dayLabel(day))
                    Text("\(day.posts.count)").font(.siloMono(11)).foregroundStyle(Theme.ink3)
                }
                .padding(.horizontal, 4)
                Panel {
                    ForEach(day.posts, id: \.id) { post in
                        entry(post).rise(when: arrived.contains(post.id))
                    }
                }
            }
        }
        if older > 0 {
            Button("Show older posts (\(older))") { withAnimation(Motion.state) { limit += FeedView.page } }
                .buttonStyle(.quiet)
                .controlSize(.small)
                .frame(maxWidth: .infinity)
        }
    }

    /// One post, whole: when and where it came from, its title, then what the Bot wrote in the reply
    /// serif. Nothing opens or closes; only a long post is cut until asked for. The actions under it
    /// are quiet words, not a reply box.
    private func entry(_ post: Silo_V1_FeedPost) -> some View {
        let long = FeedView.isLong(post.body)
        let cut = long && !open.contains(post.id)
        return VStack(alignment: .leading, spacing: 0) {
            meta(post)
            if !post.title.isEmpty {
                Text(post.title)
                    .font(.silo(15, .semibold))
                    .tracking(-0.15)
                    .foregroundStyle(Theme.ink)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.top, 6)
            }
            ProseView(text: post.body)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, maxHeight: cut ? 252 : nil, alignment: .topLeading)
                .clipped()
                .mask {
                    VStack(spacing: 0) {
                        Rectangle()
                        if cut {
                            LinearGradient(colors: [.black, .clear], startPoint: .top, endPoint: .bottom).frame(height: 40)
                        }
                    }
                }
                .padding(.top, 4)
            actions(post, long: long)
        }
        .padding(.leading, 16)
        .padding(.trailing, 8)
        .padding(.top, 14)
        .padding(.bottom, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// The dot while new, the clock, then the source, which leads to its automation or chat.
    private func meta(_ post: Silo_V1_FeedPost) -> some View {
        let source = FeedView.source(kind: post.sourceKind, name: post.sourceName)
        let chat = (post.sourceKind == "chat" || post.sourceKind == "main") && !post.chatID.isEmpty
        return HStack(spacing: 6) {
            if fresh.contains(post.id) {
                Circle().fill(Theme.cobalt).frame(width: 6, height: 6).accessibilityLabel("New")
            }
            Text(When.clock(post.createdAt))
                .font(.siloMono(11.5))
                .accessibilityLabel(When.stamp(post.createdAt))
            if !source.isEmpty {
                Text("·").accessibilityHidden(true)
                if !post.automationID.isEmpty || chat {
                    Button { Task { await openSource(post) } } label: {
                        Text(source).lineLimit(1).underline(pattern: .dot)
                    }
                    .buttonStyle(.press)
                    .accessibilityHint(post.automationID.isEmpty ? "Opens the chat" : "Opens the automation's log")
                } else {
                    Text(source).lineLimit(1)
                }
            }
        }
        .font(.silo(12))
        .foregroundStyle(Theme.ink3)
    }

    /// Read more on a long post, Discuss (the main chat), Discuss in a new chat, and for a manager
    /// the armed Delete at the end.
    private func actions(_ post: Silo_V1_FeedPost, long: Bool) -> some View {
        let whole = open.contains(post.id)
        return HStack(spacing: 18) {
            if long {
                Button(whole ? "Show less" : "Read more") {
                    withAnimation(Motion.state) {
                        if whole { open.remove(post.id) } else { open.insert(post.id) }
                    }
                }
                .buttonStyle(FeedWord(tint: Theme.cobalt))
            }
            Button("Discuss") { Task { await quote(post) } }
                .buttonStyle(FeedWord())
                .disabled(!quoting.isEmpty)
                .accessibilityHint("Takes it up in the main chat")
            Button("Discuss in a new chat") { Task { await quote(post, newChat: true) } }
                .buttonStyle(FeedWord())
                .disabled(!quoting.isEmpty)
            Spacer(minLength: 0)
            if manager {
                ArmedGlyph(symbol: "trash", label: "Delete post") { Task { await delete(post) } }
            }
        }
        .padding(.top, 6)
        .frame(minHeight: 40)
    }

    private func load() async {
        guard let botID = model.selectedBotID else { return }
        do {
            let list = try await model.client.listFeed(botID: botID)
            arrived = loaded ? Set(list.map(\.id)).subtracting(posts.map(\.id)) : []
            let unread = list.filter { !$0.read }.map(\.id)
            fresh.formUnion(unread)
            open.formUnion(FeedView.opensWith(unread))
            withAnimation(Motion.state) { posts = list }
            loaded = true
            if !unread.isEmpty { await markRead() }
        } catch {
            loaded = true
            await model.report(error)
        }
    }

    private func markRead() async {
        guard let botID = model.selectedBotID else { return }
        try? await model.client.markFeedRead(botID: botID)
        await model.refreshBots()
    }

    private func delete(_ post: Silo_V1_FeedPost) async {
        guard let botID = model.selectedBotID else { return }
        do {
            try await model.client.deleteFeedPost(botID: botID, id: post.id)
            withAnimation(Motion.state) { posts.removeAll { $0.id == post.id } }
        } catch { await model.report(error) }
    }

    /// Takes a post to the main chat (or a chat of its own while a reply runs there), or to a chat
    /// of its own with `newChat`.
    private func quote(_ post: Silo_V1_FeedPost, newChat: Bool = false) async {
        guard let botID = model.selectedBotID else { return }
        quoting = post.id
        defer { quoting = "" }
        do {
            model.openChat(try await model.client.quoteFeedPost(botID: botID, id: post.id, newChat: newChat))
            quoted += 1
        } catch { await model.report(error) }
    }

    /// The automation's log while it still exists, else the chat the post came from.
    private func openSource(_ post: Silo_V1_FeedPost) async {
        guard let botID = model.selectedBotID else { return }
        if !post.automationID.isEmpty {
            do {
                if let found = try await model.client.listAutomations(botID: botID).first(where: { $0.id == post.automationID }) {
                    automation = found
                    return
                }
            } catch {
                await model.report(error)
                return
            }
        }
        guard !post.chatID.isEmpty, post.sourceKind == "chat" || post.sourceKind == "main" else { return }
        if let chat = model.chats.first(where: { $0.id == post.chatID }) { model.openChat(chat) } else { model.showChat(post.chatID) }
    }
}

/// A post's quiet action: 12.5/500 words in `ink3` (or cobalt for Read more), never a button's
/// shape, in a 40pt hit area.
private struct FeedWord: ButtonStyle {
    var tint: Color = Theme.ink3
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.silo(12.5, .medium))
            .foregroundStyle(enabled ? (configuration.isPressed ? Theme.ink : tint) : Theme.ink3.opacity(0.5))
            .lineLimit(1)
            .frame(minHeight: 40)
            .contentShape(Rectangle())
            .animation(Motion.press, value: configuration.isPressed)
    }
}
