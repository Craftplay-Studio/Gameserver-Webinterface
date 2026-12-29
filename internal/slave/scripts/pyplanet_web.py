# Diese Datei schreibt das Webinterface bei jedem Start.
# It tells the web interface the settings of all apps and applies changes.
import asyncio, json, logging, os
from pyplanet.apps.config import AppConfig

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
STATE, CHANGES = os.path.join(ROOT, 'einstellungen.json'), os.path.join(ROOT, 'aenderungen.json')
logger = logging.getLogger(__name__)


def plain(value):
	if value is None:
		return ''
	if isinstance(value, bool):
		return 'true' if value else 'false'
	if isinstance(value, (list, dict)):
		return json.dumps(value, ensure_ascii=False)
	return str(value)


def typed(setting, value):
	if value == '':
		return None  # the default
	for c in setting.choices or ():
		if plain(c) == value:
			return c
	if setting.type == bool:
		return value == 'true'
	if setting.type in (int, float):
		return setting.type(value)
	if setting.type in (list, dict):
		return json.loads(value)
	return value


class GswWeb(AppConfig):
	name = 'gsw.webinterface'
	game_dependencies = ['trackmania', 'trackmania_next', 'shootmania']

	async def on_start(self):
		self.last = None
		self.task = asyncio.ensure_future(self.work())

	async def on_stop(self):
		self.task.cancel()

	async def work(self):
		await asyncio.sleep(5)
		while True:
			try:
				await self.change()
				await self.show()
			except Exception:
				logger.exception('Einstellungen fuer das Webinterface')
			await asyncio.sleep(3)

	async def change(self):
		if not os.path.exists(CHANGES):
			return
		with open(CHANGES, encoding='utf-8') as f:
			changes = json.load(f)
		os.remove(CHANGES)
		for app, values in changes.items():
			for key, value in values.items():
				try:
					setting = await self.instance.setting_manager.get_setting(app or None, key)
					await setting.set_value(typed(setting, value))
					await setting.get_value(refresh=True)
				except Exception as e:
					logger.error('Einstellung %s von %s: %s: %s', key, app, type(e).__name__, e)

	async def show(self):
		out = []
		for s in list(self.instance.setting_manager.recursive_settings):
			out.append(dict(
				app=s.app_label or '', key=s.key, name=str(s.name), category=str(s.category), description=str(s.description or ''), type=s.type_name,
				choices=[plain(c) for c in s.choices or ()], default=plain(s.default), value=plain(await s.get_value())))
		text = json.dumps(out, ensure_ascii=False)
		if text != self.last:
			with open(STATE + '.neu', 'w', encoding='utf-8') as f:
				f.write(text)
			os.replace(STATE + '.neu', STATE)
			self.last = text
