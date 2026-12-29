import { useAPIKeyList } from '@/api/apikey';
import { ExtensionRegion } from '@/extensions/boundary';
import { useSettingList } from '@/api/setting';
import { useNowVersion } from '@/api/update';
import { PageContent } from '@/components/common/PageContent';
import { SettingAppearance } from './Appearance';
import { SettingSystem } from './System';
import { SettingAPIKey } from './APIKey';
import { SettingLLMPrice } from './LLMPrice';
import { SettingAccount } from './Account';
import { SettingInfo } from './Info';
import { SettingLLMSync } from './LLMSync';
import { SettingLog } from './Log';
import { SettingBackup } from './Backup';
import { SettingCircuitBreaker } from './CircuitBreaker';
import { ExtensionSlot } from '@/extensions';

export function Setting() {
    const settings = useSettingList();
    const apiKeys = useAPIKeyList();
    const version = useNowVersion();
    return (
        <PageContent isLoading={settings.isLoading || apiKeys.isLoading || version.isLoading} className="grid grid-cols-1 gap-4 pb-nav-clearance md:grid-cols-2 md:items-start md:pb-[calc(1rem+var(--safe-area-bottom))]">
            <div className="flex min-w-0 flex-col gap-4">
                <ExtensionRegion id="core.settings.info"><SettingInfo /></ExtensionRegion>
                <ExtensionRegion id="core.settings.appearance"><SettingAppearance /></ExtensionRegion>
                <ExtensionRegion id="core.settings.account"><SettingAccount /></ExtensionRegion>
                <ExtensionRegion id="core.settings.system"><SettingSystem /></ExtensionRegion>
                <ExtensionRegion id="core.settings.circuitBreaker"><SettingCircuitBreaker /></ExtensionRegion>
                <ExtensionSlot id="settings.sections" className="space-y-4" />
            </div>
            <div className="flex min-w-0 flex-col gap-4">
                <ExtensionRegion id="core.settings.apiKey"><SettingAPIKey /></ExtensionRegion>
                <ExtensionRegion id="core.settings.llmPrice"><SettingLLMPrice /></ExtensionRegion>
                <ExtensionRegion id="core.settings.llmSync"><SettingLLMSync /></ExtensionRegion>
                <ExtensionRegion id="core.settings.log"><SettingLog /></ExtensionRegion>
                <ExtensionRegion id="core.settings.backup"><SettingBackup /></ExtensionRegion>
            </div>
        </PageContent>
    );
}
