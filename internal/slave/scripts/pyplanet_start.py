# Diese Datei schreibt das Webinterface bei jedem Start.
import importlib, json, logging, os, sys
ROOT = os.path.dirname(os.path.abspath(__file__))
os.environ['PYPLANET_SETTINGS_METHOD'] = 'python'
os.environ['PYPLANET_SETTINGS_MODULE'] = 'settings'


def prepare():
	"""An uploaded app that cannot be loaded must not stop the others."""
	from pyplanet.apps.apps import Apps
	from pyplanet.contrib.setting.setting import Setting
	with open(os.path.join(ROOT, 'gsw.json')) as f:
		own = json.load(f)['own']
	populate, read = Apps.populate, Setting.unserialize_value

	def careful(self, apps, in_order=False):
		good = []
		for entry in apps:
			if entry in own:
				module, _, name = entry.rpartition('.')
				try:
					importlib.import_module(entry if name.islower() else module)
				except Exception as e:
					logging.getLogger('gsw').error('Das eigene Plugin %s laesst sich nicht laden: %s: %s', entry, type(e).__name__, e)
					continue
			good.append(entry)
		return populate(self, good, in_order)

	def yes_or_no(self, value):
		# A stored False comes back as text, which would count as True.
		if self.type == bool and isinstance(value, str):
			return value.lower() not in ('', '0', 'false')
		return read(self, value)

	Apps.populate, Setting.unserialize_value = careful, yes_or_no


if __name__ == '__main__':
	sys.path[:0] = [ROOT, os.path.join(ROOT, 'plugins')]
	prepare()
	from pyplanet.core.management import execute_from_command_line
	execute_from_command_line(sys.argv)
