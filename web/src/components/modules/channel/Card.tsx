import {
	MorphingDialog,
	MorphingDialogTrigger,
	MorphingDialogContainer,
	MorphingDialogContent,
} from "@/components/ui/morphing-dialog";
import {
	CheckCircle2,
	DollarSign,
	Key,
	Layers,
	MessageSquare,
	RefreshCw,
	XCircle,
} from "lucide-react";
import { type StatsMetricsFormatted } from "@/api/stats";
import { type Channel, useEnableChannel } from "@/api/channel";
import { CardContent } from "./CardContent";
import { useTranslations } from "use-intl";
import {
	Tooltip,
	TooltipTrigger,
	TooltipContent,
} from "@/components/animate-ui/components/animate/tooltip";
import { Switch } from "@/components/ui/switch";
import { toast } from "@/components/common/Toast";
import { cn, formatMoneyParts } from "@/lib/utils";
import { ExtensionBoundary, ExtensionSlot } from "@/extensions";

interface DefaultChannelCardBodyProps {
	channel: Channel;
	stats: StatsMetricsFormatted;
	layout?: "grid" | "list";
}

export function DefaultChannelCardHeader({ channel }: { channel: Channel }) {
	const tForm = useTranslations("channel.form");
	return (
		<header data-octopus-id="core.channel.card.header" data-octopus-instance={String(channel.id)} className="relative flex items-center justify-between gap-2 pr-12">
			<Tooltip side="top" sideOffset={10} align="center">
				<TooltipTrigger asChild>
					<h3 className="flex min-w-0 items-center gap-1.5 text-lg font-bold">
						<span className="truncate">{channel.name}</span>
						{channel.auto_sync && <span className="flex size-5 shrink-0 items-center justify-center rounded-full bg-primary/10 text-primary" aria-label={tForm("autoSync")} title={tForm("autoSync")}><RefreshCw className="size-3" aria-hidden="true" /></span>}
						<span className="flex shrink-0 items-center gap-1 rounded-full border border-border bg-muted px-2 py-0.5 text-xs font-semibold text-muted-foreground">
							×{channel.rate_multiplier}
							{channel.rate_multiplier_auto_synced && <RefreshCw className="size-2.5 text-primary" aria-label={tForm("rateAutoSynced")} />}
						</span>
					</h3>
				</TooltipTrigger>
				<TooltipContent key={channel.name}>
					{channel.name}{channel.auto_sync && ` · ${tForm("autoSync")}`}{` · ×${channel.rate_multiplier}`}{channel.rate_multiplier_auto_synced && ` · ${tForm("rateAutoSynced")}`}
				</TooltipContent>
			</Tooltip>
		</header>
	);
}

export function DefaultChannelCardActions({ channel, isPending, onEnabledChange }: {
	channel: Channel;
	isPending: boolean;
	onEnabledChange: (enabled: boolean) => void;
}) {
	const t = useTranslations("channel.card");
	return <Switch checked={channel.enabled} onCheckedChange={onEnabledChange} disabled={isPending} aria-label={`${channel.name}: ${channel.enabled ? t("disable") : t("enable")}`} />;
}

export function DefaultChannelCardBody({
	channel,
	stats,
	layout = "grid",
}: DefaultChannelCardBodyProps) {
	const t = useTranslations("channel.card");
	const tForm = useTranslations("channel.form");
	const tSections = useTranslations("channel.detail.sections");
	const tMetrics = useTranslations("channel.detail.metrics");
	const isListLayout = layout === "list";

	const splitModels = (models: string) =>
		models
			.split(",")
			.map((item) => item.trim())
			.filter(Boolean);

	const modelCount = new Set([
		...splitModels(channel.model),
		...splitModels(channel.custom_model),
	]).size;
	const enabledKeyCount = channel.keys.filter((item) => item.enabled).length;

	return (
		<article className="flex flex-col gap-4 rounded-3xl border border-border bg-card transition-colors motion-reduce:transition-none hover:border-primary/50 active:bg-primary/10 text-card-foreground p-4">
			<ExtensionBoundary id="core.channel.card.header" instanceId={String(channel.id)} wrapElement wrapperClassName="contents" defaultComponent={DefaultChannelCardHeader} componentProps={{ channel }} />

			{isListLayout ? (
				<dl className="grid grid-cols-2 gap-2 lg:grid-cols-6">
					<div className="rounded-2xl border border-border/70 bg-background/80 p-2">
						<dt className="mb-1 flex items-center gap-1 text-xs text-muted-foreground">
							<MessageSquare className="size-3.5 text-primary" />
							{t("requestCount")}
						</dt>
						<dd className="text-sm font-semibold">
							{stats.request_count.formatted.value}
							<span className="ml-1 text-xs text-muted-foreground">
								{stats.request_count.formatted.unit}
							</span>
						</dd>
					</div>
					<div className="rounded-2xl border border-border/70 bg-background/80 p-2">
						<dt className="mb-1 flex items-center gap-1 text-xs text-muted-foreground">
							<Layers className="size-3.5 text-primary" />
							{tForm("model")}
						</dt>
						<dd className="text-sm font-semibold">{modelCount}</dd>
					</div>
					<div className="rounded-2xl border border-border/70 bg-background/80 p-2">
						<dt className="mb-1 flex items-center gap-1 text-xs text-muted-foreground">
							<Key className="size-3.5 text-primary" />
							{tSections("keys")}
						</dt>
						<dd className="text-sm font-semibold">
							{enabledKeyCount}/{channel.keys.length}
						</dd>
					</div>
					<div className="rounded-2xl border border-border/70 bg-background/80 p-2">
						<dt className="mb-1 flex items-center gap-1 text-xs text-muted-foreground">
							<CheckCircle2 className="size-3.5 text-emerald-600 dark:text-emerald-400" />
							{tMetrics("successRequests")}
						</dt>
						<dd className="text-sm font-semibold">
							{stats.request_success.formatted.value}
							<span className="ml-1 text-xs text-muted-foreground">
								{stats.request_success.formatted.unit}
							</span>
						</dd>
					</div>
					<div className="rounded-2xl border border-border/70 bg-background/80 p-2">
						<dt className="mb-1 flex items-center gap-1 text-xs text-muted-foreground">
							<XCircle className="size-3.5 text-destructive" />
							{tMetrics("failedRequests")}
						</dt>
						<dd className="text-sm font-semibold">
							{stats.request_failed.formatted.value}
							<span className="ml-1 text-xs text-muted-foreground">
								{stats.request_failed.formatted.unit}
							</span>
						</dd>
					</div>
					<div className="rounded-2xl border border-border/70 bg-background/80 p-2">
						<dt className="mb-1 flex items-center gap-1 text-xs text-muted-foreground">
							<DollarSign className="size-3.5 text-primary" />
							{t("totalCost")}
						</dt>
						<dd className="text-sm font-semibold tabular-nums">
							{(() => {
								const parts = formatMoneyParts(stats.total_cost);
								return (
									<>
										{parts.prefix && <span className="mr-0.5 text-xs text-muted-foreground">{parts.prefix}</span>}
										{parts.value}
										{parts.suffix && <span className="ml-0.5 text-xs text-muted-foreground">{parts.suffix}</span>}
									</>
								);
							})()}
						</dd>
					</div>
				</dl>
			) : (
				<dl className="grid grid-cols-1 gap-3">
					<div className="flex items-center justify-between rounded-2xl border border-border/70 bg-background/80 p-2">
						<div className="flex items-center gap-3">
							<span className="flex h-10 w-10 items-center justify-center rounded-lg bg-primary/10 text-primary">
								<MessageSquare className="h-5 w-5" />
							</span>
							<dt className="text-sm text-muted-foreground">
								{t("requestCount")}
							</dt>
						</div>
						<dd className="text-base">
							{stats.request_count.formatted.value}
							<span className="ml-1 text-xs text-muted-foreground">
								{stats.request_count.formatted.unit}
							</span>
						</dd>
					</div>

					<div className="flex items-center justify-between rounded-2xl border border-border/70 bg-background/80 p-2">
						<div className="flex items-center gap-3">
							<span className="flex h-10 w-10 items-center justify-center rounded-lg bg-primary/10 text-primary">
								<DollarSign className="h-5 w-5" />
							</span>
							<dt className="text-sm text-muted-foreground">
								{t("totalCost")}
							</dt>
						</div>
						<dd className="text-base tabular-nums">
							{(() => {
								const parts = formatMoneyParts(stats.total_cost);
								return (
									<>
										{parts.prefix && <span className="mr-0.5 text-xs text-muted-foreground">{parts.prefix}</span>}
										{parts.value}
										{parts.suffix && <span className="ml-0.5 text-xs text-muted-foreground">{parts.suffix}</span>}
									</>
								);
							})()}
						</dd>
					</div>
				</dl>
			)}
			<ExtensionSlot id="channel.card.footer" context={{ channel, stats }} />
		</article>
	);
}

interface DefaultChannelEditDialogBodyProps {
	channel: Channel;
	stats: StatsMetricsFormatted;
	maxWidth?: string;
}

export function DefaultChannelEditDialogBody({
	channel,
	stats,
	maxWidth,
}: DefaultChannelEditDialogBodyProps) {
	return (
		<MorphingDialogContent
			className={cn(
				"flex max-h-full w-full flex-col overflow-hidden rounded-3xl bg-card px-4 py-5 text-card-foreground sm:px-6",
				"md:max-w-xl",
			)}
			style={maxWidth ? { maxWidth } : undefined}
		>
			<div
				data-octopus-id="core.channel.edit.dialog"
				data-octopus-instance={String(channel.id)}
				className="flex min-h-0 flex-1 flex-col overflow-hidden"
			>
				<CardContent channel={channel} stats={stats} />
			</div>
		</MorphingDialogContent>
	);
}

export function Card({
	channel,
	stats,
	layout = "grid",
}: {
	channel: Channel;
	stats: StatsMetricsFormatted;
	layout?: "grid" | "list";
}) {
	const t = useTranslations("channel.card");
	const tDetailTitle = useTranslations("channel.detail.title");
	const enableChannel = useEnableChannel();

	const handleEnableChange = (checked: boolean) => {
		enableChannel.mutate(
			{ id: channel.id, enabled: checked },
			{
				onSuccess: () => {
					toast.success(checked ? t("toast.enabled") : t("toast.disabled"));
				},
				onError: (error) => {
					toast.error(error.message);
				},
			},
		);
	};

	return (
		<MorphingDialog>
			<div className="relative">
				<MorphingDialogTrigger
					className="w-full"
					ariaLabel={`${tDetailTitle("view")}: ${channel.name}`}
				>
					<ExtensionBoundary
						id="core.channel.card"
						instanceId={String(channel.id)}
						wrapElement
						defaultComponent={DefaultChannelCardBody}
						componentProps={{ channel, stats, layout }}
					/>
				</MorphingDialogTrigger>
				<ExtensionBoundary id="core.channel.card.actions" instanceId={String(channel.id)} wrapElement wrapperClassName="absolute right-4 top-4 z-10 flex size-9 items-center justify-center" defaultComponent={DefaultChannelCardActions} componentProps={{ channel, isPending: enableChannel.isPending, onEnabledChange: handleEnableChange }} />
			</div>

			<MorphingDialogContainer>
				<ExtensionBoundary
					id="core.channel.edit.dialog"
					defaultComponent={DefaultChannelEditDialogBody}
					componentProps={{ channel, stats }}
				/>
			</MorphingDialogContainer>
		</MorphingDialog>
	);
}
