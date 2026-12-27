import * as React from 'react';
import * as ReactDOM from 'react-dom';
import * as ReactDOMClient from 'react-dom/client';
import * as JSXRuntime from 'react/jsx-runtime';
import * as JSXDevRuntime from 'react/jsx-dev-runtime';
import { useTheme } from '@/provider/theme-context';
import { useResolvedRoutes } from '@/route/config';
import { useNavStore } from '@/components/modules/navbar';
import * as Button from '@/components/ui/button';
import { buttonVariants } from '@/components/ui/button-variants';
import * as Input from '@/components/ui/input';
import * as Badge from '@/components/ui/badge';
import { badgeVariants } from '@/components/ui/badge-variants';
import * as Label from '@/components/ui/label';
import * as Switch from '@/components/ui/switch';
import * as Select from '@/components/ui/select';
import * as Field from '@/components/ui/field';
import * as Table from '@/components/ui/table';
import * as Accordion from '@/components/ui/accordion';
import * as Popover from '@/components/ui/popover';
import * as AlertDialog from '@/components/ui/alert-dialog';
import * as Tooltip from '@/components/animate-ui/components/animate/tooltip';
import * as Tabs from '@/components/animate-ui/components/animate/tabs';
import { cn } from '@/lib/utils';
import { getModelIcon } from '@/lib/model-icons';
import {
    ArrowLeft, ArrowRight, Check, CheckCircle2, ChevronDown, ChevronUp, Copy,
    Download, Ellipsis, ExternalLink, Info, LoaderCircle, Menu, Plus, RefreshCw,
    Search, Settings, ShieldAlert, Trash2, X, XCircle,
} from 'lucide-react';

/** 外部模块只依赖此公共对象；所有组件和 Hook 均复用宿主实例。 */
export const sharedExtensionModules = Object.freeze({
    react: React,
    reactDom: ReactDOM,
    reactDomClient: ReactDOMClient,
    jsxRuntime: JSXRuntime,
    jsxDevRuntime: JSXDevRuntime,
    theme: Object.freeze({ useTheme }),
    shell: Object.freeze({ useRoutes: useResolvedRoutes, useNavigation: useNavStore }),
    icons: Object.freeze({
        ArrowLeft, ArrowRight, Check, CheckCircle2, ChevronDown, ChevronUp, Copy,
        Download, Ellipsis, ExternalLink, Info, LoaderCircle, Menu, Plus, RefreshCw,
        Search, Settings, ShieldAlert, Trash2, X, XCircle, getModelIcon,
    }),
    components: Object.freeze({
        buttonVariants, badgeVariants,
        ...Button, ...Input, ...Badge, ...Label, ...Switch, ...Select, ...Field,
        ...Table, ...Accordion, ...Popover, ...AlertDialog,
        ...Tooltip, ...Tabs,
    }),
    cn,
});
