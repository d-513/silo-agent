import QuickLook
import SiloClient
import SwiftUI

extension Silo_V1_ArtifactItem: @retroactive Identifiable {}

/// Files, skills and apps this Bot has handed over across conversations, newest first. Press to
/// open the latest version; older versions are in the card's menu, with a public link for a file or
/// an app. A skill is saved to the Workspace's skills from its card. Web: `web/src/Artifacts.tsx`.
struct ArtifactsPage: View {
    @Environment(AppModel.self) private var model
    @State private var items: [Silo_V1_ArtifactItem] = []
    @State private var loaded = false
    @State private var preview: URL?
    @State private var app: IdentifiedURL?
    @State private var opening = ""
    @State private var deleting: Silo_V1_ArtifactItem?
    @State private var sharing: Silo_V1_ArtifactItem?
    /// The skill being saved, by id.
    @State private var saving = ""
    @State private var savedSkill = 0

    var body: some View {
        PageScroll(spacing: 14) {
            if !loaded {
                SkeletonRows(count: 4, height: 64)
            } else if items.isEmpty {
                EmptyWell(symbol: "shippingbox", title: "No artifacts yet",
                          message: "When the Bot hands you a file, a skill or an app, it is kept here across versions.")
            } else {
                ForEach(items) { item in
                    VStack(alignment: .leading, spacing: 6) {
                        caption(item)
                        card(item)
                    }
                }
            }
        }
        .quickLookPreview($preview)
        .sheet(item: $app) { SafariView(url: $0.url).ignoresSafeArea() }
        .sheet(item: $sharing) { ArtifactShareSheet(item: $0) }
        .sensoryFeedback(.success, trigger: savedSkill)
        .confirmSlip(item: $deleting, title: { _ in "Delete this artifact?" }, message: "Every kept version is forgotten. Files in the workspace stay.",
                     action: { "Delete \($0.title.isEmpty ? "artifact" : $0.title)" }) { item in
            Task { await delete(item) }
        }
        .refreshable { await load() }
        .task(id: model.selectedBotID) { await load() }
    }

    /// When it was handed over, where from, and the path it came from.
    private func caption(_ item: Silo_V1_ArtifactItem) -> some View {
        HStack(spacing: 5) {
            Text(When.stamp(item.updatedAt.isEmpty ? item.createdAt : item.updatedAt)).font(.siloMono(12)).layoutPriority(1)
            let source = sourceWords(item)
            if !source.isEmpty {
                Text("·").accessibilityHidden(true)
                Text(source).lineLimit(1)
            }
            if !item.path.isEmpty {
                Text("·").accessibilityHidden(true)
                Text(item.path).font(.siloMono(12)).lineLimit(1).truncationMode(.middle)
            }
        }
        .font(.silo(12))
        .foregroundStyle(Theme.ink3)
        .padding(.horizontal, 4)
    }

    private func sourceWords(_ item: Silo_V1_ArtifactItem) -> String {
        switch item.sourceKind {
        case "automation": return "Automation · \(item.sourceName)"
        case "channel": return "Channel · \(item.sourceName)"
        default: return item.sourceName
        }
    }

    private func card(_ item: Silo_V1_ArtifactItem) -> some View {
        let shape = RoundedRectangle(cornerRadius: Theme.Radius.card, style: .continuous)
        return HStack(spacing: 4) {
            Button { Task { await open(item, item.versions.last) } } label: {
                ArtifactRow(item: item)
            }
            .buttonStyle(.press)
            skillSave(item)
            if opening == item.id {
                Spinner(size: 15).frame(width: 40, height: 40)
            } else {
                menu(item)
            }
        }
        .padding(.leading, 12)
        .padding(.trailing, 4)
        .padding(.vertical, 10)
        .background(Theme.surface, in: shape)
        .overlay(shape.stroke(Theme.line))
    }

    /// Save skill on a skill's card while its newest version is not saved; a check once it is.
    @ViewBuilder
    private func skillSave(_ item: Silo_V1_ArtifactItem) -> some View {
        if let latest = item.versions.last {
            switch artifactSkillSave(item, version: latest.n) {
            case .unsaved:
                Button { Task { await saveSkill(item, latest) } } label: {
                    if saving == item.id { Spinner(size: 13, color: Theme.onInk) } else { Text("Save skill") }
                }
                .buttonStyle(.ink)
                .controlSize(.small)
                .disabled(!saving.isEmpty)
            case .saved:
                Image(systemName: "checkmark")
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(Theme.emerald)
                    .frame(width: 32, height: 32)
                    .transition(.scale(scale: 0.6).combined(with: .opacity))
                    .accessibilityLabel("Saved to your skills")
            case .none:
                EmptyView()
            }
        }
    }

    private func menu(_ item: Silo_V1_ArtifactItem) -> some View {
        SiloMenu {
            MenuRow(title: item.type == "app" ? "Open app" : "Open", symbol: item.type == "app" ? "macwindow" : "eye") {
                Task { await open(item, item.versions.last) }
            }
            if artifactCanShare(item) {
                MenuRow(title: "Share a public link", symbol: "link") { sharing = item }
            }
            if let latest = item.versions.last, artifactSkillSave(item, version: latest.n) == .unsaved {
                MenuRow(title: "Save skill", symbol: "square.and.arrow.down") { Task { await saveSkill(item, latest) } }
            }
            if !item.chatID.isEmpty, let chat = model.chats.first(where: { $0.id == item.chatID }) {
                MenuRow(title: "Open chat", symbol: "bubble.left.and.bubble.right") { model.openChat(chat) }
            }
            if item.versions.count > 1 {
                MenuDivider()
                MenuHeading(text: "Versions")
                ForEach(item.versions.reversed(), id: \.n) { v in
                    MenuRow(title: "v\(v.n) · \(relativeTime(v.createdAt))", enabled: !v.gone) { Task { await open(item, v) } }
                }
            }
            MenuDivider()
            MenuRow(title: "Delete", symbol: "trash", destructive: true) { deleting = item }
        } label: {
            Image(systemName: "ellipsis")
                .font(.system(size: 14, weight: .medium))
                .foregroundStyle(Theme.ink2)
                .frame(width: 40, height: 40)
        }
        .accessibilityLabel("More for \(item.title.isEmpty ? item.path : item.title)")
    }

    private func load() async {
        guard let botID = model.selectedBotID else { return }
        do { items = try await model.client.listArtifacts(botID: botID) } catch { await model.report(error) }
        loaded = true
    }

    private func open(_ item: Silo_V1_ArtifactItem, _ version: Silo_V1_ArtifactVersion?) async {
        guard let botID = model.selectedBotID, let version, opening.isEmpty else { return }
        opening = item.id
        defer { opening = "" }
        if item.type == "app" {
            do {
                if let url = URL(string: try await model.client.openArtifactApp(botID: botID, artifactID: item.id, version: version.n)) {
                    app = IdentifiedURL(url: url)
                }
            } catch { await model.report(error) }
            return
        }
        preview = await model.fetchArtifact(item, version: version)
    }

    /// Installs the version the card shows (the pinned files, not the folder as it is now) into the
    /// Bot's Workspace; the list then says it is saved.
    private func saveSkill(_ item: Silo_V1_ArtifactItem, _ version: Silo_V1_ArtifactVersion) async {
        guard let botID = model.selectedBotID, saving.isEmpty else { return }
        saving = item.id
        defer { saving = "" }
        do {
            _ = try await model.client.saveSkill(botID: botID, artifactID: item.id, version: version.n, path: item.path, runID: version.runID)
            if let index = items.firstIndex(where: { $0.id == item.id }) {
                withAnimation(Motion.settle(0.26)) { items[index].saved = version.n }
            }
            savedSkill += 1
        } catch { await model.report(error) }
        await load()
    }

    private func delete(_ item: Silo_V1_ArtifactItem) async {
        guard let botID = model.selectedBotID else { return }
        do {
            try await model.client.deleteArtifact(botID: botID, id: item.id)
            withAnimation(Motion.state) { items.removeAll { $0.id == item.id } }
        } catch { await model.report(error) }
    }
}

private struct ArtifactRow: View {
    let item: Silo_V1_ArtifactItem

    var body: some View {
        HStack(spacing: 12) {
            thumbnail
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.silo(14.5, .medium)).foregroundStyle(Theme.ink).lineLimit(1)
                Text(subtitle).font(.silo(12.5)).foregroundStyle(Theme.ink3).lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .contentShape(Rectangle())
    }

    private var latest: Silo_V1_ArtifactVersion? { item.versions.last }

    private var title: String {
        if !item.title.isEmpty { return item.title }
        if let name = latest?.name, !name.isEmpty { return name }
        return item.path
    }

    private var subtitle: String {
        let kind = item.type == "app" ? "App" : item.type == "skill" ? "Skill" : "File"
        let saved = latest.map { artifactSkillSave(item, version: $0.n) == .saved } ?? false
        var parts: [String] = [saved ? "Skill · saved to your skills" : kind]
        if item.versions.count > 1 { parts.append("v\(item.versions.count)") }
        if let size = latest?.size, size > 0 { parts.append(formatBytes(size)) }
        return parts.joined(separator: " · ")
    }

    @ViewBuilder
    private var thumbnail: some View {
        let shape = RoundedRectangle(cornerRadius: Theme.Radius.sm, style: .continuous)
        if let data = latest.flatMap({ imageData($0.previewImage) }), let image = UIImage(data: data) {
            Image(uiImage: image).resizable().scaledToFill().frame(width: 44, height: 44).clipShape(shape)
        } else if item.type == "app" || item.type == "skill" {
            Image(systemName: item.type == "app" ? "macwindow" : "scroll")
                .font(.system(size: 18))
                .foregroundStyle(Theme.ink2)
                .frame(width: 44, height: 44)
                .background(Theme.well, in: shape)
        } else {
            // The extension in a small well; a PDF's is vermilion.
            let ext = ((latest?.name ?? item.path) as NSString).pathExtension.uppercased().prefix(4)
            Text(ext.isEmpty ? "FILE" : String(ext))
                .font(.silo(10.5, .semibold))
                .tracking(0.4)
                .foregroundStyle(ext == "PDF" ? Theme.vermilion : Theme.ink2)
                .frame(width: 44, height: 44)
                .background(ext == "PDF" ? Theme.vermilionPale : Theme.well, in: shape)
        }
    }

    /// An emit-time preview arrives as a data URL.
    private func imageData(_ url: String) -> Data? {
        guard url.hasPrefix("data:"), let comma = url.firstIndex(of: ",") else { return nil }
        return Data(base64Encoded: String(url[url.index(after: comma)...]))
    }
}

/// A public link to one version of a file or an app, readable by anyone with it even while the Bot
/// is stopped: made, shown, shared and removed here. Web: `SharePanel` in `web/src/Artifact.tsx`.
private struct ArtifactShareSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let item: Silo_V1_ArtifactItem
    @State private var version: Int32 = 0
    @State private var shares: [Silo_V1_ArtifactShare] = []
    @State private var available = true
    @State private var loaded = false
    @State private var busy = false
    @State private var failure: String?

    private var versions: [Silo_V1_ArtifactVersion] { item.versions.filter { !$0.gone } }
    private var share: Silo_V1_ArtifactShare? { shares.first { $0.version == version } }

    var body: some View {
        VStack(spacing: 0) {
            SheetHead(title: "Public link", cancel: "Done", onCancel: { dismiss() })
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    Text(item.title.isEmpty ? item.path : item.title)
                        .font(.silo(15, .medium))
                        .foregroundStyle(Theme.ink)
                        .lineLimit(2)
                    if versions.count > 1 {
                        SiloPicker(label: "Version", options: versions.reversed().map { (value: $0.n, label: "v\($0.n) · \(relativeTime($0.createdAt))") },
                                   selection: $version)
                    }
                    content
                    if let failure { ErrorLine(text: failure) }
                }
                .padding(16)
            }
        }
        .background(Theme.surface)
        .siloSheet(detents: [.medium, .large])
        .sensoryFeedback(.success, trigger: share?.id) { _, new in new != nil }
        .task {
            if version == 0 { version = versions.last?.n ?? item.versions.last?.n ?? 0 }
            await load()
        }
    }

    @ViewBuilder
    private var content: some View {
        if !loaded {
            SkeletonRows(count: 1)
        } else if !available {
            Text(artifactShareUnavailable)
                .font(.silo(13.5))
                .foregroundStyle(Theme.ink2)
                .fixedSize(horizontal: false, vertical: true)
        } else if let share {
            HStack(spacing: 4) {
                Text(share.url)
                    .font(.siloMono(13))
                    .foregroundStyle(Theme.ink)
                    .textSelection(.enabled)
                    .lineLimit(3)
                    .frame(maxWidth: .infinity, alignment: .leading)
                CopyButton(text: share.url)
            }
            .padding(.leading, 12)
            .padding(.vertical, 4)
            .background(Theme.well, in: RoundedRectangle(cornerRadius: Theme.Radius.control, style: .continuous))
            .rise()
            HStack(spacing: 8) {
                ShareLink(item: share.url) {
                    HStack(spacing: 6) {
                        Image(systemName: "square.and.arrow.up").font(.system(size: 13, weight: .medium))
                        Text("Share link")
                    }
                }
                .buttonStyle(.ink)
                Spacer(minLength: 0)
                ArmedButton(title: "Remove link", armedTitle: "Tap again to remove", small: true) { Task { await remove(share) } }
            }
        } else {
            Text(artifactShareNote(version: version))
                .font(.silo(13.5))
                .foregroundStyle(Theme.ink2)
                .fixedSize(horizontal: false, vertical: true)
            Button { Task { await make() } } label: {
                HStack(spacing: 6) {
                    if busy { Spinner(size: 13, color: Theme.onInk) } else { Image(systemName: "link").font(.system(size: 13, weight: .medium)) }
                    Text("Create link")
                }
            }
            .buttonStyle(.ink)
            .disabled(busy)
        }
    }

    private func load() async {
        guard let botID = model.selectedBotID else { return }
        do {
            let answer = try await model.client.listArtifactShares(botID: botID, artifactID: item.id)
            shares = answer.shares
            available = answer.available
        } catch {
            available = false
            failure = (error as? SiloError)?.errorDescription ?? error.localizedDescription
        }
        loaded = true
    }

    private func make() async {
        guard let botID = model.selectedBotID, !busy else { return }
        busy = true
        failure = nil
        defer { busy = false }
        do {
            let made = try await model.client.shareArtifact(botID: botID, artifactID: item.id, version: version)
            withAnimation(Motion.state) { shares.append(made) }
        } catch {
            failure = (error as? SiloError)?.errorDescription ?? error.localizedDescription
        }
    }

    private func remove(_ share: Silo_V1_ArtifactShare) async {
        guard let botID = model.selectedBotID else { return }
        failure = nil
        do {
            try await model.client.deleteArtifactShare(botID: botID, id: share.id)
            withAnimation(Motion.state) { shares.removeAll { $0.id == share.id } }
        } catch {
            failure = (error as? SiloError)?.errorDescription ?? error.localizedDescription
        }
    }
}

extension Silo_V1_AuditEvent: @retroactive Identifiable {}

/// What the Bot's guards decided: approvals, the output filter, the network filter. "Needs
/// attention" is what was flagged for a human.
struct AuditPage: View {
    @Environment(AppModel.self) private var model
    @State private var view = "attention"
    @State private var summary: Silo_V1_AuditSummaryResponse?
    @State private var events: [Silo_V1_AuditEvent] = []
    @State private var cursor = ""
    @State private var more = false
    @State private var query = ""
    @State private var loaded = false

    var body: some View {
        PageScroll(spacing: 12) {
            Segmented(options: [(value: "attention", label: "Needs attention"), (value: "", label: "Everything")], selection: $view)
            SearchBox(prompt: "Search the timeline", text: $query) { Task { await load(reset: true) } }
            if let summary {
                Text("\(summary.requests) requests · \(summary.blocked) blocked · \(summary.flagged) flagged in the last \(summary.trafficDays) days. Lines are kept for \(summary.detailDays) days.")
                    .font(.silo(12.5))
                    .foregroundStyle(Theme.ink3)
                    .padding(.horizontal, 4)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !loaded {
                SkeletonRows(count: 5, height: 56)
            } else if events.isEmpty {
                EmptyWell(symbol: "checkmark.shield", title: view == "attention" ? "Nothing needs your attention" : "Nothing on the timeline yet")
            } else {
                Panel {
                    ForEach(events) { event in
                        AuditRow(event: event)
                    }
                }
            }
            if more {
                Button("Load older") { Task { await load(reset: false) } }
                    .buttonStyle(.quiet)
                    .controlSize(.small)
                    .frame(maxWidth: .infinity)
            }
        }
        .onChange(of: query) { _, value in if value.isEmpty { Task { await load(reset: true) } } }
        .onChange(of: view) { Task { await load(reset: true) } }
        .refreshable { await load(reset: true) }
        .task(id: model.selectedBotID) {
            await load(reset: true)
            guard let botID = model.selectedBotID else { return }
            summary = try? await model.client.auditSummary(botID: botID)
            if model.selectedBot?.auditUnseen ?? 0 > 0 {
                try? await model.client.markAuditRead(botID: botID)
                await model.refreshBots()
            }
        }
    }

    private func load(reset: Bool) async {
        guard let botID = model.selectedBotID else { return }
        do {
            let page = try await model.client.listAuditEvents(botID: botID, view: view, query: query, cursor: reset ? "" : cursor)
            events = reset ? page.events : events + page.events
            cursor = page.nextCursor
            more = page.more
        } catch { await model.report(error) }
        loaded = true
    }
}

private struct AuditRow: View {
    @Environment(AppModel.self) private var model
    let event: Silo_V1_AuditEvent

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                verdict
                Text(event.action).font(.siloMono(12.5)).foregroundStyle(Theme.ink).lineLimit(1)
                Spacer(minLength: 6)
                Text(When.run(event.at)).font(.silo(12)).foregroundStyle(Theme.ink3).lineLimit(1)
            }
            Text(line).font(.silo(12.5)).foregroundStyle(Theme.ink2).lineLimit(3)
            if !event.chatID.isEmpty {
                Button {
                    if let chat = model.chats.first(where: { $0.id == event.chatID }) { model.openChat(chat) } else { model.showChat(event.chatID) }
                } label: {
                    Text(event.chatTitle.isEmpty ? "Open the conversation" : event.chatTitle)
                        .font(.silo(12.5))
                        .foregroundStyle(Theme.cobalt)
                        .lineLimit(1)
                        .frame(minHeight: 26)
                }
                .buttonStyle(.press)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
    }

    private var line: String {
        var parts = [who]
        if !event.host.isEmpty { parts.append(event.port > 0 ? "\(event.host):\(event.port)" : event.host) }
        let reason = why
        if !reason.isEmpty { parts.append(reason) }
        if !event.detail.isEmpty { parts.append(event.detail) }
        if event.bytesUp > 0 || event.bytesDown > 0 { parts.append("↑ \(formatBytes(event.bytesUp)) ↓ \(formatBytes(event.bytesDown))") }
        return parts.joined(separator: " · ")
    }

    private var who: String {
        switch event.actor {
        case "egress": return "Network filter"
        case "filter": return "Output filter"
        case "auto": return "Auto-approval"
        case "worker": return "The Bot"
        default: return event.actor
        }
    }

    private var why: String {
        [
            "threat_list": "On a threat list",
            "private": "A private address",
            "blocked_host": "On the blocked list",
            "exfil_sink": "Upload to a host that swallows data",
            "surrogate_leak": "A stand-in secret sent in the clear",
            "secret_shape": "Something shaped like a secret",
            "upload_budget": "Over the upload budget",
            "beaconing": "Calling out at a steady beat",
        ][event.reason] ?? event.reason
    }

    private var verdict: Chip {
        switch event.decision {
        case "deny", "auto_deny", "block": return Chip(text: "Denied", tint: Theme.vermilion, fill: Theme.vermilionPale)
        case "output_withhold": return Chip(text: "Withheld", tint: Theme.vermilion, fill: Theme.vermilionPale)
        case "allow", "auto_allow", "allow_once": return Chip(text: "Allowed", tint: Theme.emerald, fill: Theme.emerald.opacity(0.1))
        case "flag", "output_flag": return Chip(text: "Flagged", tint: Theme.cobalt, fill: Theme.cobaltPale)
        case "output_unchecked": return Chip(text: "Unchecked")
        default: return Chip(text: event.decision.isEmpty ? "Unknown" : event.decision)
        }
    }
}
