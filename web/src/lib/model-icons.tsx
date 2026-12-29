import type { ComponentType } from 'react';
import { Sparkles } from 'lucide-react';
import type { SvgIconProps } from '@thesvg/react';
import OpenAIIcon from '@thesvg/react/openai';
import CodexIcon from '@thesvg/react/codex';
import SoraIcon from '@thesvg/react/sora-openai';
import ClaudeIcon from '@thesvg/react/claude';
import GeminiIcon from '@thesvg/react/gemini';
import DeepSeekIcon from '@thesvg/react/deepseek';
import MistralIcon from '@thesvg/react/mistral';
import QwenIcon from '@thesvg/react/qwen';
import MetaIcon from '@thesvg/react/meta';
import CohereIcon from '@thesvg/react/cohere';
import PerplexityIcon from '@thesvg/react/perplexity';
import ZhipuIcon from '@thesvg/react/zhipu';
import YiIcon from '@thesvg/react/yi';
import KimiIcon from '@thesvg/react/kimi';
import MinimaxIcon from '@thesvg/react/minimax';
import DoubaoIcon from '@thesvg/react/doubao';
import HunyuanIcon from '@thesvg/react/hunyuan';
import LongCatIcon from '@thesvg/react/longcat';
import SparkIcon from '@thesvg/react/spark';
import WenxinIcon from '@thesvg/react/wenxin';
import NvidiaIcon from '@thesvg/react/nvidia-nemotron';
import GrokIcon from '@thesvg/react/grok-xai';
import GoogleIcon from '@thesvg/react/google';
import InternLMIcon from '@thesvg/react/internlm';
import StepfunIcon from '@thesvg/react/stepfun';
import GemmaIcon from '@thesvg/react/gemma-google';
import MicrosoftIcon from '@thesvg/react/microsoft';
import KwaiKATIcon from '@thesvg/react/kwaikat-kat-coder';
import XiaomiMimoIcon from '@thesvg/react/xiaomi-mimo';
import AzureIcon from '@thesvg/react/azure';
import AwsIcon from '@thesvg/react/aws';
import TogetherIcon from '@thesvg/react/together-ai';
import FireworksIcon from '@thesvg/react/fireworks';
import ReplicateIcon from '@thesvg/react/replicate';
import HuggingFaceIcon from '@thesvg/react/hugging-face';
import GroqIcon from '@thesvg/react/groq';
import OllamaIcon from '@thesvg/react/ollama';
import OpenRouterIcon from '@thesvg/react/openrouter';
import CloudflareIcon from '@thesvg/react/cloudflare';
import CerebrasIcon from '@thesvg/react/cerebras';
import SambaNovaIcon from '@thesvg/react/sambanova';
import NovitaIcon from '@thesvg/react/novita';
import VolcengineIcon from '@thesvg/react/volcengine';
import SiliconCloudIcon from '@thesvg/react/siliconcloud-siliconflow';
import V0Icon from '@thesvg/react/v0-vercel';
import BaichuanIcon from '@thesvg/react/baichuan';
import JambaIcon from '@thesvg/react/ai21labs-jamba';
import JinaIcon from '@thesvg/react/jina-ai';
import VoyageIcon from '@thesvg/react/voyage';
import BaaiIcon from '@thesvg/react/baai';
import KlingIcon from '@thesvg/react/kling';
import FluxIcon from '@thesvg/react/flux-black-forest-labs';
import MidjourneyIcon from '@thesvg/react/midjourney';
import StabilityIcon from '@thesvg/react/stability-stablediffusion';
import IdeogramIcon from '@thesvg/react/ideogram';
import RecraftIcon from '@thesvg/react/recraft';
import SunoIcon from '@thesvg/react/suno';

type IconComponent = ComponentType<SvgIconProps>;

type ModelIconConfig = {
    prefixes: string[];
    Icon: IconComponent;
    className?: string;
    color: string;
};

// Provider patterns intentionally match the model suffix after the first slash,
// preserving the fork's support for channel/model names such as "qwen/gpt-4".
const MODEL_ICON_PATTERNS: ModelIconConfig[] = [
    { prefixes: ['gpt-', 'o1', 'o3', 'o4', 'chatgpt', 'text-embedding', 'dall-e', 'openai', 'whisper-', 'tts-1', 'omni-moderation', 'text-moderation'], Icon: OpenAIIcon, color: '#10A37F' },
    { prefixes: ['codex'], Icon: CodexIcon, className: 'fill-current', color: '#000000' },
    { prefixes: ['sora'], Icon: SoraIcon, color: '#000000' },
    { prefixes: ['claude', 'anthropic'], Icon: ClaudeIcon, color: '#D7765A' },
    { prefixes: ['gemini', 'nano-banana', 'deep-research-preview', 'deep-research-max-preview'], Icon: GeminiIcon, color: '#4285F4' },
    { prefixes: ['gemma'], Icon: GemmaIcon, color: '#4285F4' },
    { prefixes: ['palm', 'google', 'lyria', 'veo', 'imagen-'], Icon: GoogleIcon, color: '#4285F4' },
    { prefixes: ['xiaomi', 'mimo'], Icon: XiaomiMimoIcon, color: '#FF6900' },
    { prefixes: ['deepseek'], Icon: DeepSeekIcon, color: '#4D6BFE' },
    { prefixes: ['grok', 'xai'], Icon: GrokIcon, color: '#000000' },
    { prefixes: ['qwen', 'qwq', 'qvq', 'alibaba'], Icon: QwenIcon, className: 'fill-current text-[#6B4EFF] dark:text-[#B2A4FF]', color: '#6B4EFF' },
    { prefixes: ['glm', 'chatglm', 'zhipu', 'z-ai'], Icon: ZhipuIcon, color: '#3C5BFC' },
    { prefixes: ['minimax', 'abab'], Icon: MinimaxIcon, color: '#1A1A2E' },
    { prefixes: ['moonshot', 'kimi'], Icon: KimiIcon, color: '#000000' },
    { prefixes: ['mistral', 'mixtral', 'codestral', 'pixtral', 'ministral', 'magistral', 'devstral', 'voxtral'], Icon: MistralIcon, color: '#F7D046' },
    { prefixes: ['llama', 'meta-llama', 'meta', 'muse-'], Icon: MetaIcon, color: '#0668E1' },
    { prefixes: ['doubao', 'skylark', 'bytedance', 'seedream', 'seedance'], Icon: DoubaoIcon, color: '#00D6C2' },
    { prefixes: ['yi-', '01-ai'], Icon: YiIcon, color: '#1B1464' },
    // TheSVG 4.1.11 把底圆画在图案上方，改用同色圆形背景承托原有路径。
    { prefixes: ['hunyuan', 'hy3', 'hy4', 'hy-mt'], Icon: HunyuanIcon, className: 'rounded-full bg-[#0055E9] [&>circle:last-child]:hidden', color: '#0052D9' },
    { prefixes: ['longcat'], Icon: LongCatIcon, className: 'fill-current text-[#15803D] dark:text-[#29E154]', color: '#29E154' },
    { prefixes: ['spark'], Icon: SparkIcon, color: '#0078FF' },
    { prefixes: ['ernie', 'wenxin', 'baidu'], Icon: WenxinIcon, color: '#2932E1' },
    { prefixes: ['internlm'], Icon: InternLMIcon, color: '#2F54EB' },
    { prefixes: ['stepfun', 'step-', 'stepaudio-'], Icon: StepfunIcon, color: '#5B5CFF' },
    { prefixes: ['nvidia', 'nemotron'], Icon: NvidiaIcon, color: '#76B900' },
    { prefixes: ['azure'], Icon: AzureIcon, color: '#0078D4' },
    { prefixes: ['aws', 'amazon', 'bedrock'], Icon: AwsIcon, color: '#FF9900' },
    { prefixes: ['volcengine'], Icon: VolcengineIcon, color: '#3370FF' },
    { prefixes: ['siliconflow', 'siliconcloud'], Icon: SiliconCloudIcon, color: '#7C3AED' },
    { prefixes: ['groq'], Icon: GroqIcon, color: '#F55036' },
    { prefixes: ['together'], Icon: TogetherIcon, color: '#0F6FFF' },
    { prefixes: ['fireworks'], Icon: FireworksIcon, color: '#FF6B00' },
    { prefixes: ['replicate'], Icon: ReplicateIcon, className: 'brightness-0 dark:invert', color: '#000000' },
    { prefixes: ['ollama'], Icon: OllamaIcon, className: 'dark:invert', color: '#FFFFFF' },
    { prefixes: ['openrouter'], Icon: OpenRouterIcon, className: 'fill-current stroke-current', color: '#6366F1' },
    { prefixes: ['cloudflare'], Icon: CloudflareIcon, color: '#F38020' },
    { prefixes: ['cerebras'], Icon: CerebrasIcon, color: '#FF5722' },
    { prefixes: ['sambanova'], Icon: SambaNovaIcon, color: '#FF6B00' },
    { prefixes: ['novita'], Icon: NovitaIcon, color: '#7C3AED' },
    { prefixes: ['huggingface', 'hugging-face', 'hf'], Icon: HuggingFaceIcon, color: '#FFD21E' },
    { prefixes: ['cohere', 'command', 'north-mini-', 'north-small-', 'c4ai-aya-'], Icon: CohereIcon, color: '#39594D' },
    { prefixes: ['perplexity', 'sonar'], Icon: PerplexityIcon, color: '#20B8CD' },
    { prefixes: ['phi-'], Icon: MicrosoftIcon, color: '#00BCF2' },
    { prefixes: ['kat'], Icon: KwaiKATIcon, color: '#1969FC' },
    { prefixes: ['v0-'], Icon: V0Icon, color: '#000000' },
    { prefixes: ['baichuan'], Icon: BaichuanIcon, color: '#C2410C' },
    { prefixes: ['jamba', 'ai21'], Icon: JambaIcon, color: '#000000' },
    { prefixes: ['jina-'], Icon: JinaIcon, color: '#0F766E' },
    { prefixes: ['voyage'], Icon: VoyageIcon, className: 'dark:[&_path]:fill-current', color: '#012E33' },
    { prefixes: ['bge-', 'baai'], Icon: BaaiIcon, color: '#1D4ED8' },
    { prefixes: ['kling'], Icon: KlingIcon, color: '#0F766E' },
    { prefixes: ['flux', 'black-forest-labs'], Icon: FluxIcon, color: '#000000' },
    { prefixes: ['midjourney', 'mj-'], Icon: MidjourneyIcon, className: '[&_path]:stroke-current', color: '#000000' },
    { prefixes: ['stable-diffusion', 'stability', 'sdxl', 'sd3-'], Icon: StabilityIcon, color: '#6B4EFF' },
    { prefixes: ['ideogram'], Icon: IdeogramIcon, className: 'fill-current', color: '#000000' },
    { prefixes: ['recraft'], Icon: RecraftIcon, color: '#000000' },
    { prefixes: ['suno'], Icon: SunoIcon, color: '#000000' },
];

const DEFAULT_CONFIG = { Icon: Sparkles, className: 'text-muted-foreground', color: '#475569' };

const DARK_SAFE_BRAND_COLORS: Record<string, string> = {
    '#000000': '#E5E7EB',
    '#1A1A2E': '#A5B4FC',
    '#1B1464': '#93C5FD',
    '#39594D': '#8BD6A2',
    '#475569': '#CBD5E1',
    '#6B4EFF': '#B2A4FF',
    '#C2410C': '#FDBA74',
    '#0F766E': '#5EEAD4',
    '#012E33': '#99F6E4',
    '#1D4ED8': '#93C5FD',
};

const LIGHT_SAFE_BRAND_COLORS: Record<string, string> = {
    '#FFFFFF': '#374151',
    '#29E154': '#15803D',
    '#FFD21E': '#B45309',
    '#F7D046': '#A16207',
};

/** 返回在当前主题下具备可读对比度的品牌前景色。 */
export function getSafeBrandColor(color: string, theme: 'light' | 'dark'): string {
    const key = color.toUpperCase();
    return (theme === 'dark' ? DARK_SAFE_BRAND_COLORS[key] : LIGHT_SAFE_BRAND_COLORS[key]) ?? color;
}

export function getModelIcon(modelName: string): { Icon: IconComponent; className?: string; color: string } {
    const nameToMatch = modelName.includes('/') ? modelName.slice(modelName.indexOf('/') + 1) : modelName;
    const lowerName = nameToMatch.toLowerCase();
    for (const { prefixes, Icon, className, color } of MODEL_ICON_PATTERNS) {
        if (prefixes.some((prefix) => lowerName.startsWith(prefix))) {
            return { Icon, className, color };
        }
    }
    return DEFAULT_CONFIG;
}
